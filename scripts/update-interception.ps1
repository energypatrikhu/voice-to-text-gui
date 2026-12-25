param(
    [ValidateSet("Update", "PrepareRuntime")]
    [string] $Mode = "Update",
    [string] $Version,
    [string] $Sha256
)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version Latest

$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$sourceRoot = Join-Path $repoRoot "backend/native/interception"
$updaterScriptPath = $MyInvocation.MyCommand.Path
$cacheRoot = Join-Path $repoRoot "backend/cache/native/windows/amd64"
$noticePath = Join-Path $repoRoot "backend/resources/licenses/Interception-NOTICE.txt"
$defaultInterceptionVersion = "v1.0.1"
$interceptionKnownArchiveHashes = @{
    "v1.0.1" = "AD038963D6413055765128B0B931F6E765147C9916DBA79E65D872B261F9AF10"
}
$tempRoot = Join-Path ([System.IO.Path]::GetTempPath()) ("voice-to-text-interception-" + [guid]::NewGuid().ToString("N"))
$utf8NoBom = New-Object System.Text.UTF8Encoding -ArgumentList $false

function Get-GitHubHeaders([string] $UserAgent) {
    $headers = @{
        Accept = "application/vnd.github+json"
        "X-GitHub-Api-Version" = "2022-11-28"
        "User-Agent" = $UserAgent
    }

    $token = $env:GH_TOKEN
    if ([string]::IsNullOrWhiteSpace($token)) {
        $token = $env:GITHUB_TOKEN
    }
    if (-not [string]::IsNullOrWhiteSpace($token)) {
        $headers.Authorization = "Bearer $($token.Trim())"
    }
    return $headers
}

function Get-LatestStableRelease {
    $uri = "https://api.github.com/repos/oblitum/Interception/releases?per_page=100"
    $releases = Invoke-RestMethod -Method Get -Uri $uri -Headers (Get-GitHubHeaders "voice-to-text-interception-updater") -UseBasicParsing -TimeoutSec 30
    $stable = @(
        $releases | Where-Object {
            -not $_.draft -and -not $_.prerelease -and
            $_.tag_name -match '^[vV]?\d+\.\d+\.\d+$'
        } | ForEach-Object {
            [pscustomobject]@{
                Release = $_
                Version = [version]::Parse(($_.tag_name -replace '^[vV]', ''))
            }
        } | Sort-Object -Property Version -Descending
    )
    if ($stable.Count -eq 0) {
        throw "No published stable semantic-version release was found for oblitum/Interception."
    }
    return $stable[0].Release
}

function Resolve-ReleaseCommit([string] $Tag) {
    $escapedTag = [uri]::EscapeDataString($Tag)
    $headers = Get-GitHubHeaders "voice-to-text-interception-updater"
    $reference = Invoke-RestMethod -Method Get -Uri "https://api.github.com/repos/oblitum/Interception/git/ref/tags/$escapedTag" -Headers $headers -UseBasicParsing -TimeoutSec 30

    # Git tags may be lightweight (direct commit) or annotated (tag object).
    while ($reference.object.type -eq "tag") {
        $reference = Invoke-RestMethod -Method Get -Uri "https://api.github.com/repos/oblitum/Interception/git/tags/$($reference.object.sha)" -Headers $headers -UseBasicParsing -TimeoutSec 30
    }
    if ($reference.object.type -ne "commit" -or $reference.object.sha -notmatch '^[0-9a-fA-F]{40}$') {
        throw "The upstream release tag '$Tag' did not resolve to a commit."
    }
    return $reference.object.sha.ToLowerInvariant()
}

function Get-ReleaseAsset($Release, [string] $Name) {
    $matches = @($Release.assets | Where-Object { $_.name -eq $Name })
    if ($matches.Count -ne 1 -or [string]::IsNullOrWhiteSpace($matches[0].browser_download_url)) {
        throw "Release $($Release.tag_name) must contain exactly one '$Name' asset with a download URL."
    }
    return $matches[0]
}

function Get-Sha256([string] $Path) {
    $algorithm = [System.Security.Cryptography.SHA256]::Create()
    $fileStream = $null
    try {
        $fileStream = [System.IO.File]::OpenRead($Path)
        $hashBytes = $algorithm.ComputeHash($fileStream)
        return [BitConverter]::ToString($hashBytes).Replace("-", "").ToLowerInvariant()
    }
    finally {
        if ($null -ne $fileStream) {
            $fileStream.Dispose()
        }
        $algorithm.Dispose()
    }
}

function Get-AssetChecksum($Release, $Asset, [string] $ArchivePath) {
    $digestProperty = $Asset.PSObject.Properties["digest"]
    if ($null -ne $digestProperty -and $digestProperty.Value -match '^sha256:([0-9a-fA-F]{64})$') {
        $expected = $Matches[1].ToLowerInvariant()
        $actual = (Get-Sha256 $ArchivePath)
        if ($actual -ne $expected) {
            throw "Interception archive SHA-256 mismatch: got $actual, expected $expected."
        }
        return $expected
    }

    $checksumAssets = @($Release.assets | Where-Object { $_.name -eq "SHA256SUMS.txt" })
    if ($checksumAssets.Count -eq 1) {
        $checksumPath = Join-Path $tempRoot "SHA256SUMS.txt"
        Invoke-WebRequest -Uri $checksumAssets[0].browser_download_url -OutFile $checksumPath -UseBasicParsing -TimeoutSec 60
        $namePattern = [regex]::Escape($Asset.name)
        $content = [System.IO.File]::ReadAllText($checksumPath)
        $match = [regex]::Match($content, "(?im)^\s*([0-9a-f]{64})\s+\*?$namePattern\s*$")
        if ($match.Success) {
            $expected = $match.Groups[1].Value.ToLowerInvariant()
            $actual = (Get-Sha256 $ArchivePath)
            if ($actual -ne $expected) {
                throw "Interception archive SHA-256 mismatch: got $actual, expected $expected."
            }
            return $expected
        }
    }

    # Interception v1.0.1 does not publish an upstream checksum. For a manually
    # invoked update task, pin the digest of the TLS-downloaded release asset;
    # all normal builds then verify against this committed digest.
    Write-Warning "Upstream did not publish a SHA-256 digest for $($Asset.name). Pinning the locally computed digest from this HTTPS download; review it before committing."
    return (Get-Sha256 $ArchivePath)
}

function Copy-ZipEntryToFile($Entry, [string] $Destination) {
    $input = $null
    $output = $null
    try {
        $input = $Entry.Open()
        $output = [System.IO.File]::Open($Destination, [System.IO.FileMode]::Create, [System.IO.FileAccess]::Write, [System.IO.FileShare]::None)
        $input.CopyTo($output)
    }
    finally {
        if ($null -ne $output) { $output.Dispose() }
        if ($null -ne $input) { $input.Dispose() }
    }
}

function Get-PinnedAssetChecksum($Release, $Asset, [string] $Override) {
    if (-not [string]::IsNullOrWhiteSpace($Override)) {
        if ($Override -notmatch '^[0-9a-fA-F]{64}
    $temporary = $Path + ".update-" + [guid]::NewGuid().ToString("N")
    try {
        [System.IO.File]::WriteAllText($temporary, $Content, $utf8NoBom)
        Move-Item -LiteralPath $temporary -Destination $Path -Force
    }
    finally {
        Remove-Item -LiteralPath $temporary -Force -ErrorAction SilentlyContinue
    }
}

New-Item -ItemType Directory -Force -Path $tempRoot | Out-Null
try {
    if ([string]::IsNullOrWhiteSpace($Version)) {
        $release = Get-LatestStableRelease
    }
    else {
        $tag = $Version.Trim()
        if ($tag -notmatch '^[vV]') { $tag = "v$tag" }
        $release = Invoke-RestMethod -Method Get -Uri "https://api.github.com/repos/oblitum/Interception/releases/tags/$([uri]::EscapeDataString($tag))" -Headers (Get-GitHubHeaders "voice-to-text-interception-updater") -UseBasicParsing -TimeoutSec 30
        if ($release.draft -or $release.prerelease) {
            throw "Interception release '$tag' is a draft or prerelease."
        }
    }

    $tag = [string] $release.tag_name
    if ($tag -notmatch '^[vV]?\d+\.\d+\.\d+$') {
        throw "Unsupported Interception release tag '$tag'. Expected a semantic version."
    }
    if ($release.draft -or $release.prerelease) {
        throw "Interception release '$tag' is not a published stable release."
    }

    $commit = Resolve-ReleaseCommit $tag
    Write-Host "Updating vendored Interception source from oblitum/Interception@$tag ($commit)."

    $cPath = Join-Path $tempRoot "interception.c"
    $hPath = Join-Path $tempRoot "interception.h"
    $commitUrl = "https://raw.githubusercontent.com/oblitum/Interception/$commit/library"
    Invoke-WebRequest -Uri "$commitUrl/interception.c" -OutFile $cPath -UseBasicParsing -TimeoutSec 60
    Invoke-WebRequest -Uri "$commitUrl/interception.h" -OutFile $hPath -UseBasicParsing -TimeoutSec 60

    $cText = [System.IO.File]::ReadAllText($cPath)
    $hText = [System.IO.File]::ReadAllText($hPath)
    foreach ($symbol in @("interception_create_context", "interception_get_hardware_id", "interception_send", "interception_destroy_context")) {
        if (-not $cText.Contains($symbol)) {
            throw "Upstream Interception C source is missing required API implementation '$symbol'."
        }
    }
    foreach ($symbol in @("INTERCEPTION_STATIC", "InterceptionKeyStroke", "interception_create_context", "interception_send")) {
        if (-not $hText.Contains($symbol)) {
            throw "Upstream interception.h is missing required API declaration '$symbol'."
        }
    }
    if ($cText -notmatch '(?m)^\s*#include\s+"interception\.h"') {
        throw "Upstream Interception C source does not include interception.h as expected."
    }

    $asset = Get-ReleaseAsset $release "Interception.zip"
    $archivePath = Join-Path $tempRoot "Interception.zip"
    Invoke-WebRequest -Uri $asset.browser_download_url -OutFile $archivePath -UseBasicParsing -TimeoutSec 120
    $archiveHash = Get-AssetChecksum $release $asset $archivePath

    Add-Type -AssemblyName System.IO.Compression
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $archive = [System.IO.Compression.ZipFile]::OpenRead($archivePath)
    try {
        $installerEntries = @(
            $archive.Entries | Where-Object {
                $_.FullName.Replace("\\", "/") -match '(?i)(^|/)command line installer/install-interception\.exe$'
            }
        )
        if ($installerEntries.Count -ne 1 -or $installerEntries[0].Length -le 0 -or $installerEntries[0].Length -gt 32MB) {
            throw "Release $tag does not contain exactly one valid command line installer."
        }
    }
    finally {
        $archive.Dispose()
    }

    $runtimeScript = [System.IO.File]::ReadAllText($runtimeScriptPath)
    $versionPattern = '\$defaultInterceptionVersion\s*=\s*"[^"]+"'
    if ([regex]::Matches($runtimeScript, $versionPattern).Count -ne 1) {
        throw "Could not uniquely locate defaultInterceptionVersion in prepare-native-runtime.ps1."
    }
    $runtimeScript = [regex]::Replace($runtimeScript, $versionPattern, ('$defaultInterceptionVersion = "' + $tag + '"'))

    $tablePattern = '(?ms)\$interceptionKnownArchiveHashes\s*=\s*@\{(?<body>.*?)\}'
    $tableMatch = [regex]::Match($runtimeScript, $tablePattern)
    if (-not $tableMatch.Success) {
        throw "Could not locate interceptionKnownArchiveHashes in prepare-native-runtime.ps1."
    }
    $hashes = @{}
    foreach ($entry in [regex]::Matches($tableMatch.Groups["body"].Value, '"(?<version>[^"]+)"\s*=\s*"(?<hash>[0-9a-fA-F]{64})"')) {
        $hashes[$entry.Groups["version"].Value] = $entry.Groups["hash"].Value.ToUpperInvariant()
    }
    $hashes[$tag] = $archiveHash.ToUpperInvariant()
    $hashLines = @($hashes.Keys | Sort-Object | ForEach-Object {
        '    "' + $_ + '" = "' + $hashes[$_] + '"'
    })
    $newTable = '$interceptionKnownArchiveHashes = @{' + "`n" + ($hashLines -join "`n") + "`n}"
    $runtimeScript = $runtimeScript.Substring(0, $tableMatch.Index) + $newTable + $runtimeScript.Substring($tableMatch.Index + $tableMatch.Length)

    $notice = [System.IO.File]::ReadAllText($noticePath)
    # Remove an older release line first so rerunning this task never duplicates it.
    $notice = [regex]::Replace($notice, '(?m)^Pinned release: .*\r?\n', '')
    $revisionPattern = '(?m)^Pinned revision: [0-9a-fA-F]{40}$'
    if ([regex]::Matches($notice, $revisionPattern).Count -ne 1) {
        throw "Could not uniquely locate the pinned Interception source revision in Interception-NOTICE.txt."
    }
    $notice = [regex]::Replace($notice, $revisionPattern, ("Pinned release: " + $tag + "`nPinned revision: " + $commit))

    # All downloads, format checks, and pin calculations succeeded; now update the tracked files.
    Update-RequiredText (Join-Path $sourceRoot "interception.c") ([System.IO.File]::ReadAllText($cPath))
    Update-RequiredText (Join-Path $sourceRoot "interception.h") ([System.IO.File]::ReadAllText($hPath))
    Update-RequiredText $runtimeScriptPath $runtimeScript
    Update-RequiredText $noticePath $notice

    Write-Host "[UPDATED] Vendored Interception C API: $tag ($commit)"
    Write-Host "[UPDATED] Runtime version pin: $tag"
    Write-Host "[PINNED] Release archive SHA-256: $archiveHash"
    Write-Host "Review the resulting source, version, checksum, and notice changes before committing them."
}
finally {
    Remove-Item -LiteralPath $tempRoot -Recurse -Force -ErrorAction SilentlyContinue
}
) {
            throw "A SHA-256 override must contain exactly 64 hexadecimal characters."
        }
        return $Override.ToLowerInvariant()
    }

    $digestProperty = $Asset.PSObject.Properties["digest"]
    if ($null -ne $digestProperty -and $digestProperty.Value -match '^sha256:([0-9a-fA-F]{64})
    $temporary = $Path + ".update-" + [guid]::NewGuid().ToString("N")
    try {
        [System.IO.File]::WriteAllText($temporary, $Content, $utf8NoBom)
        Move-Item -LiteralPath $temporary -Destination $Path -Force
    }
    finally {
        Remove-Item -LiteralPath $temporary -Force -ErrorAction SilentlyContinue
    }
}

New-Item -ItemType Directory -Force -Path $tempRoot | Out-Null
try {
    if ([string]::IsNullOrWhiteSpace($Version)) {
        $release = Get-LatestStableRelease
    }
    else {
        $tag = $Version.Trim()
        if ($tag -notmatch '^[vV]') { $tag = "v$tag" }
        $release = Invoke-RestMethod -Method Get -Uri "https://api.github.com/repos/oblitum/Interception/releases/tags/$([uri]::EscapeDataString($tag))" -Headers (Get-GitHubHeaders "voice-to-text-interception-updater") -UseBasicParsing -TimeoutSec 30
        if ($release.draft -or $release.prerelease) {
            throw "Interception release '$tag' is a draft or prerelease."
        }
    }

    $tag = [string] $release.tag_name
    if ($tag -notmatch '^[vV]?\d+\.\d+\.\d+$') {
        throw "Unsupported Interception release tag '$tag'. Expected a semantic version."
    }
    if ($release.draft -or $release.prerelease) {
        throw "Interception release '$tag' is not a published stable release."
    }

    $commit = Resolve-ReleaseCommit $tag
    Write-Host "Updating vendored Interception source from oblitum/Interception@$tag ($commit)."

    $cPath = Join-Path $tempRoot "interception.c"
    $hPath = Join-Path $tempRoot "interception.h"
    $commitUrl = "https://raw.githubusercontent.com/oblitum/Interception/$commit/library"
    Invoke-WebRequest -Uri "$commitUrl/interception.c" -OutFile $cPath -UseBasicParsing -TimeoutSec 60
    Invoke-WebRequest -Uri "$commitUrl/interception.h" -OutFile $hPath -UseBasicParsing -TimeoutSec 60

    $cText = [System.IO.File]::ReadAllText($cPath)
    $hText = [System.IO.File]::ReadAllText($hPath)
    foreach ($symbol in @("interception_create_context", "interception_get_hardware_id", "interception_send", "interception_destroy_context")) {
        if (-not $cText.Contains($symbol)) {
            throw "Upstream Interception C source is missing required API implementation '$symbol'."
        }
    }
    foreach ($symbol in @("INTERCEPTION_STATIC", "InterceptionKeyStroke", "interception_create_context", "interception_send")) {
        if (-not $hText.Contains($symbol)) {
            throw "Upstream interception.h is missing required API declaration '$symbol'."
        }
    }
    if ($cText -notmatch '(?m)^\s*#include\s+"interception\.h"') {
        throw "Upstream Interception C source does not include interception.h as expected."
    }

    $asset = Get-ReleaseAsset $release "Interception.zip"
    $archivePath = Join-Path $tempRoot "Interception.zip"
    Invoke-WebRequest -Uri $asset.browser_download_url -OutFile $archivePath -UseBasicParsing -TimeoutSec 120
    $archiveHash = Get-AssetChecksum $release $asset $archivePath

    Add-Type -AssemblyName System.IO.Compression
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $archive = [System.IO.Compression.ZipFile]::OpenRead($archivePath)
    try {
        $installerEntries = @(
            $archive.Entries | Where-Object {
                $_.FullName.Replace("\\", "/") -match '(?i)(^|/)command line installer/install-interception\.exe$'
            }
        )
        if ($installerEntries.Count -ne 1 -or $installerEntries[0].Length -le 0 -or $installerEntries[0].Length -gt 32MB) {
            throw "Release $tag does not contain exactly one valid command line installer."
        }
    }
    finally {
        $archive.Dispose()
    }

    $runtimeScript = [System.IO.File]::ReadAllText($runtimeScriptPath)
    $versionPattern = '\$defaultInterceptionVersion\s*=\s*"[^"]+"'
    if ([regex]::Matches($runtimeScript, $versionPattern).Count -ne 1) {
        throw "Could not uniquely locate defaultInterceptionVersion in prepare-native-runtime.ps1."
    }
    $runtimeScript = [regex]::Replace($runtimeScript, $versionPattern, ('$defaultInterceptionVersion = "' + $tag + '"'))

    $tablePattern = '(?ms)\$interceptionKnownArchiveHashes\s*=\s*@\{(?<body>.*?)\}'
    $tableMatch = [regex]::Match($runtimeScript, $tablePattern)
    if (-not $tableMatch.Success) {
        throw "Could not locate interceptionKnownArchiveHashes in prepare-native-runtime.ps1."
    }
    $hashes = @{}
    foreach ($entry in [regex]::Matches($tableMatch.Groups["body"].Value, '"(?<version>[^"]+)"\s*=\s*"(?<hash>[0-9a-fA-F]{64})"')) {
        $hashes[$entry.Groups["version"].Value] = $entry.Groups["hash"].Value.ToUpperInvariant()
    }
    $hashes[$tag] = $archiveHash.ToUpperInvariant()
    $hashLines = @($hashes.Keys | Sort-Object | ForEach-Object {
        '    "' + $_ + '" = "' + $hashes[$_] + '"'
    })
    $newTable = '$interceptionKnownArchiveHashes = @{' + "`n" + ($hashLines -join "`n") + "`n}"
    $runtimeScript = $runtimeScript.Substring(0, $tableMatch.Index) + $newTable + $runtimeScript.Substring($tableMatch.Index + $tableMatch.Length)

    $notice = [System.IO.File]::ReadAllText($noticePath)
    # Remove an older release line first so rerunning this task never duplicates it.
    $notice = [regex]::Replace($notice, '(?m)^Pinned release: .*\r?\n', '')
    $revisionPattern = '(?m)^Pinned revision: [0-9a-fA-F]{40}$'
    if ([regex]::Matches($notice, $revisionPattern).Count -ne 1) {
        throw "Could not uniquely locate the pinned Interception source revision in Interception-NOTICE.txt."
    }
    $notice = [regex]::Replace($notice, $revisionPattern, ("Pinned release: " + $tag + "`nPinned revision: " + $commit))

    # All downloads, format checks, and pin calculations succeeded; now update the tracked files.
    Update-RequiredText (Join-Path $sourceRoot "interception.c") ([System.IO.File]::ReadAllText($cPath))
    Update-RequiredText (Join-Path $sourceRoot "interception.h") ([System.IO.File]::ReadAllText($hPath))
    Update-RequiredText $runtimeScriptPath $runtimeScript
    Update-RequiredText $noticePath $notice

    Write-Host "[UPDATED] Vendored Interception C API: $tag ($commit)"
    Write-Host "[UPDATED] Runtime version pin: $tag"
    Write-Host "[PINNED] Release archive SHA-256: $archiveHash"
    Write-Host "Review the resulting source, version, checksum, and notice changes before committing them."
}
finally {
    Remove-Item -LiteralPath $tempRoot -Recurse -Force -ErrorAction SilentlyContinue
}
) {
        return $Matches[1].ToLowerInvariant()
    }

    $checksumAssets = @($Release.assets | Where-Object { $_.name -eq "SHA256SUMS.txt" })
    if ($checksumAssets.Count -eq 1) {
        $checksumPath = Join-Path $tempRoot "SHA256SUMS-runtime.txt"
        try {
            Invoke-WebRequest -Uri $checksumAssets[0].browser_download_url -OutFile $checksumPath -UseBasicParsing -TimeoutSec 60
            $content = [System.IO.File]::ReadAllText($checksumPath)
            $namePattern = [regex]::Escape($Asset.name)
            $match = [regex]::Match($content, "(?im)^\s*([0-9a-f]{64})\s+\*?$namePattern\s*$")
            if ($match.Success) {
                return $match.Groups[1].Value.ToLowerInvariant()
            }
        }
        finally {
            Remove-Item -LiteralPath $checksumPath -Force -ErrorAction SilentlyContinue
        }
    }

    if ($interceptionKnownArchiveHashes.ContainsKey($Release.tag_name)) {
        return $interceptionKnownArchiveHashes[$Release.tag_name].ToLowerInvariant()
    }
    throw "No trusted SHA-256 pin is available for Interception $($Release.tag_name). Supply -Sha256 or update the committed checksum pin first."
}

function Download-VerifiedAsset($Asset, [string] $Destination, [string] $ExpectedSha256) {
    if ((Test-Path -LiteralPath $Destination -PathType Leaf) -and
        (Get-Sha256 $Destination) -eq $ExpectedSha256) {
        return
    }

    $temporary = $Destination + ".download"
    try {
        Write-Host "Downloading and verifying $($Asset.name)..."
        Invoke-WebRequest -Uri $Asset.browser_download_url -OutFile $temporary -UseBasicParsing -TimeoutSec 120
        $actual = Get-Sha256 $temporary
        if ($actual -ne $ExpectedSha256) {
            throw "SHA-256 verification failed for $($Asset.name): got $actual, expected $ExpectedSha256."
        }
        Move-Item -LiteralPath $temporary -Destination $Destination -Force
    }
    finally {
        Remove-Item -LiteralPath $temporary -Force -ErrorAction SilentlyContinue
    }
}

function Ensure-InterceptionRuntime {
    $selectedVersion = $Version
    if ([string]::IsNullOrWhiteSpace($selectedVersion)) {
        $selectedVersion = $env:INTERCEPTION_VERSION
    }
    if ([string]::IsNullOrWhiteSpace($selectedVersion)) {
        $selectedVersion = $defaultInterceptionVersion
    }

    $tag = $selectedVersion.Trim()
    if (-not $tag.StartsWith("v", [System.StringComparison]::OrdinalIgnoreCase)) {
        $tag = "v$tag"
    }
    if ($tag -notmatch '^[vV]?\d+\.\d+\.\d+
    $temporary = $Path + ".update-" + [guid]::NewGuid().ToString("N")
    try {
        [System.IO.File]::WriteAllText($temporary, $Content, $utf8NoBom)
        Move-Item -LiteralPath $temporary -Destination $Path -Force
    }
    finally {
        Remove-Item -LiteralPath $temporary -Force -ErrorAction SilentlyContinue
    }
}

New-Item -ItemType Directory -Force -Path $tempRoot | Out-Null
try {
    if ([string]::IsNullOrWhiteSpace($Version)) {
        $release = Get-LatestStableRelease
    }
    else {
        $tag = $Version.Trim()
        if ($tag -notmatch '^[vV]') { $tag = "v$tag" }
        $release = Invoke-RestMethod -Method Get -Uri "https://api.github.com/repos/oblitum/Interception/releases/tags/$([uri]::EscapeDataString($tag))" -Headers (Get-GitHubHeaders "voice-to-text-interception-updater") -UseBasicParsing -TimeoutSec 30
        if ($release.draft -or $release.prerelease) {
            throw "Interception release '$tag' is a draft or prerelease."
        }
    }

    $tag = [string] $release.tag_name
    if ($tag -notmatch '^[vV]?\d+\.\d+\.\d+$') {
        throw "Unsupported Interception release tag '$tag'. Expected a semantic version."
    }
    if ($release.draft -or $release.prerelease) {
        throw "Interception release '$tag' is not a published stable release."
    }

    $commit = Resolve-ReleaseCommit $tag
    Write-Host "Updating vendored Interception source from oblitum/Interception@$tag ($commit)."

    $cPath = Join-Path $tempRoot "interception.c"
    $hPath = Join-Path $tempRoot "interception.h"
    $commitUrl = "https://raw.githubusercontent.com/oblitum/Interception/$commit/library"
    Invoke-WebRequest -Uri "$commitUrl/interception.c" -OutFile $cPath -UseBasicParsing -TimeoutSec 60
    Invoke-WebRequest -Uri "$commitUrl/interception.h" -OutFile $hPath -UseBasicParsing -TimeoutSec 60

    $cText = [System.IO.File]::ReadAllText($cPath)
    $hText = [System.IO.File]::ReadAllText($hPath)
    foreach ($symbol in @("interception_create_context", "interception_get_hardware_id", "interception_send", "interception_destroy_context")) {
        if (-not $cText.Contains($symbol)) {
            throw "Upstream Interception C source is missing required API implementation '$symbol'."
        }
    }
    foreach ($symbol in @("INTERCEPTION_STATIC", "InterceptionKeyStroke", "interception_create_context", "interception_send")) {
        if (-not $hText.Contains($symbol)) {
            throw "Upstream interception.h is missing required API declaration '$symbol'."
        }
    }
    if ($cText -notmatch '(?m)^\s*#include\s+"interception\.h"') {
        throw "Upstream Interception C source does not include interception.h as expected."
    }

    $asset = Get-ReleaseAsset $release "Interception.zip"
    $archivePath = Join-Path $tempRoot "Interception.zip"
    Invoke-WebRequest -Uri $asset.browser_download_url -OutFile $archivePath -UseBasicParsing -TimeoutSec 120
    $archiveHash = Get-AssetChecksum $release $asset $archivePath

    Add-Type -AssemblyName System.IO.Compression
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $archive = [System.IO.Compression.ZipFile]::OpenRead($archivePath)
    try {
        $installerEntries = @(
            $archive.Entries | Where-Object {
                $_.FullName.Replace("\\", "/") -match '(?i)(^|/)command line installer/install-interception\.exe$'
            }
        )
        if ($installerEntries.Count -ne 1 -or $installerEntries[0].Length -le 0 -or $installerEntries[0].Length -gt 32MB) {
            throw "Release $tag does not contain exactly one valid command line installer."
        }
    }
    finally {
        $archive.Dispose()
    }

    $runtimeScript = [System.IO.File]::ReadAllText($runtimeScriptPath)
    $versionPattern = '\$defaultInterceptionVersion\s*=\s*"[^"]+"'
    if ([regex]::Matches($runtimeScript, $versionPattern).Count -ne 1) {
        throw "Could not uniquely locate defaultInterceptionVersion in prepare-native-runtime.ps1."
    }
    $runtimeScript = [regex]::Replace($runtimeScript, $versionPattern, ('$defaultInterceptionVersion = "' + $tag + '"'))

    $tablePattern = '(?ms)\$interceptionKnownArchiveHashes\s*=\s*@\{(?<body>.*?)\}'
    $tableMatch = [regex]::Match($runtimeScript, $tablePattern)
    if (-not $tableMatch.Success) {
        throw "Could not locate interceptionKnownArchiveHashes in prepare-native-runtime.ps1."
    }
    $hashes = @{}
    foreach ($entry in [regex]::Matches($tableMatch.Groups["body"].Value, '"(?<version>[^"]+)"\s*=\s*"(?<hash>[0-9a-fA-F]{64})"')) {
        $hashes[$entry.Groups["version"].Value] = $entry.Groups["hash"].Value.ToUpperInvariant()
    }
    $hashes[$tag] = $archiveHash.ToUpperInvariant()
    $hashLines = @($hashes.Keys | Sort-Object | ForEach-Object {
        '    "' + $_ + '" = "' + $hashes[$_] + '"'
    })
    $newTable = '$interceptionKnownArchiveHashes = @{' + "`n" + ($hashLines -join "`n") + "`n}"
    $runtimeScript = $runtimeScript.Substring(0, $tableMatch.Index) + $newTable + $runtimeScript.Substring($tableMatch.Index + $tableMatch.Length)

    $notice = [System.IO.File]::ReadAllText($noticePath)
    # Remove an older release line first so rerunning this task never duplicates it.
    $notice = [regex]::Replace($notice, '(?m)^Pinned release: .*\r?\n', '')
    $revisionPattern = '(?m)^Pinned revision: [0-9a-fA-F]{40}$'
    if ([regex]::Matches($notice, $revisionPattern).Count -ne 1) {
        throw "Could not uniquely locate the pinned Interception source revision in Interception-NOTICE.txt."
    }
    $notice = [regex]::Replace($notice, $revisionPattern, ("Pinned release: " + $tag + "`nPinned revision: " + $commit))

    # All downloads, format checks, and pin calculations succeeded; now update the tracked files.
    Update-RequiredText (Join-Path $sourceRoot "interception.c") ([System.IO.File]::ReadAllText($cPath))
    Update-RequiredText (Join-Path $sourceRoot "interception.h") ([System.IO.File]::ReadAllText($hPath))
    Update-RequiredText $runtimeScriptPath $runtimeScript
    Update-RequiredText $noticePath $notice

    Write-Host "[UPDATED] Vendored Interception C API: $tag ($commit)"
    Write-Host "[UPDATED] Runtime version pin: $tag"
    Write-Host "[PINNED] Release archive SHA-256: $archiveHash"
    Write-Host "Review the resulting source, version, checksum, and notice changes before committing them."
}
finally {
    Remove-Item -LiteralPath $tempRoot -Recurse -Force -ErrorAction SilentlyContinue
}
) {
        throw "Unsupported Interception version '$tag'. Expected a semantic version."
    }

    $headers = Get-GitHubHeaders "voice-to-text-interception-runtime"
    $releaseUri = "https://api.github.com/repos/oblitum/Interception/releases/tags/$([uri]::EscapeDataString($tag))"
    $release = Invoke-RestMethod -Method Get -Uri $releaseUri -Headers $headers -UseBasicParsing -TimeoutSec 30
    if ($release.draft -or $release.prerelease -or $release.tag_name -ne $tag) {
        throw "Interception release '$tag' is not a published stable release."
    }

    $asset = Get-ReleaseAsset $release "Interception.zip"
    $shaOverride = $Sha256
    if ([string]::IsNullOrWhiteSpace($shaOverride)) {
        $shaOverride = $env:INTERCEPTION_SHA256
    }
    $expectedHash = Get-PinnedAssetChecksum $release $asset $shaOverride

    New-Item -ItemType Directory -Force -Path $cacheRoot | Out-Null
    $archivePath = Join-Path $cacheRoot "interception-runtime.zip"
    $versionPath = Join-Path $cacheRoot "interception-version.txt"
    $installerPath = Join-Path $cacheRoot "install-interception.exe"
    Remove-Item -LiteralPath (Join-Path $cacheRoot "interception.dll") -Force -ErrorAction SilentlyContinue

    Download-VerifiedAsset $asset $archivePath $expectedHash

    Add-Type -AssemblyName System.IO.Compression
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $archive = [System.IO.Compression.ZipFile]::OpenRead($archivePath)
    $temporaryInstaller = $installerPath + ".tmp"
    try {
        $installerEntries = @(
            $archive.Entries | Where-Object {
                $_.FullName.Replace("\", "/") -match '(?i)(^|/)command line installer/install-interception\.exe
    $temporary = $Path + ".update-" + [guid]::NewGuid().ToString("N")
    try {
        [System.IO.File]::WriteAllText($temporary, $Content, $utf8NoBom)
        Move-Item -LiteralPath $temporary -Destination $Path -Force
    }
    finally {
        Remove-Item -LiteralPath $temporary -Force -ErrorAction SilentlyContinue
    }
}

New-Item -ItemType Directory -Force -Path $tempRoot | Out-Null
try {
    if ([string]::IsNullOrWhiteSpace($Version)) {
        $release = Get-LatestStableRelease
    }
    else {
        $tag = $Version.Trim()
        if ($tag -notmatch '^[vV]') { $tag = "v$tag" }
        $release = Invoke-RestMethod -Method Get -Uri "https://api.github.com/repos/oblitum/Interception/releases/tags/$([uri]::EscapeDataString($tag))" -Headers (Get-GitHubHeaders "voice-to-text-interception-updater") -UseBasicParsing -TimeoutSec 30
        if ($release.draft -or $release.prerelease) {
            throw "Interception release '$tag' is a draft or prerelease."
        }
    }

    $tag = [string] $release.tag_name
    if ($tag -notmatch '^[vV]?\d+\.\d+\.\d+$') {
        throw "Unsupported Interception release tag '$tag'. Expected a semantic version."
    }
    if ($release.draft -or $release.prerelease) {
        throw "Interception release '$tag' is not a published stable release."
    }

    $commit = Resolve-ReleaseCommit $tag
    Write-Host "Updating vendored Interception source from oblitum/Interception@$tag ($commit)."

    $cPath = Join-Path $tempRoot "interception.c"
    $hPath = Join-Path $tempRoot "interception.h"
    $commitUrl = "https://raw.githubusercontent.com/oblitum/Interception/$commit/library"
    Invoke-WebRequest -Uri "$commitUrl/interception.c" -OutFile $cPath -UseBasicParsing -TimeoutSec 60
    Invoke-WebRequest -Uri "$commitUrl/interception.h" -OutFile $hPath -UseBasicParsing -TimeoutSec 60

    $cText = [System.IO.File]::ReadAllText($cPath)
    $hText = [System.IO.File]::ReadAllText($hPath)
    foreach ($symbol in @("interception_create_context", "interception_get_hardware_id", "interception_send", "interception_destroy_context")) {
        if (-not $cText.Contains($symbol)) {
            throw "Upstream Interception C source is missing required API implementation '$symbol'."
        }
    }
    foreach ($symbol in @("INTERCEPTION_STATIC", "InterceptionKeyStroke", "interception_create_context", "interception_send")) {
        if (-not $hText.Contains($symbol)) {
            throw "Upstream interception.h is missing required API declaration '$symbol'."
        }
    }
    if ($cText -notmatch '(?m)^\s*#include\s+"interception\.h"') {
        throw "Upstream Interception C source does not include interception.h as expected."
    }

    $asset = Get-ReleaseAsset $release "Interception.zip"
    $archivePath = Join-Path $tempRoot "Interception.zip"
    Invoke-WebRequest -Uri $asset.browser_download_url -OutFile $archivePath -UseBasicParsing -TimeoutSec 120
    $archiveHash = Get-AssetChecksum $release $asset $archivePath

    Add-Type -AssemblyName System.IO.Compression
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $archive = [System.IO.Compression.ZipFile]::OpenRead($archivePath)
    try {
        $installerEntries = @(
            $archive.Entries | Where-Object {
                $_.FullName.Replace("\\", "/") -match '(?i)(^|/)command line installer/install-interception\.exe$'
            }
        )
        if ($installerEntries.Count -ne 1 -or $installerEntries[0].Length -le 0 -or $installerEntries[0].Length -gt 32MB) {
            throw "Release $tag does not contain exactly one valid command line installer."
        }
    }
    finally {
        $archive.Dispose()
    }

    $runtimeScript = [System.IO.File]::ReadAllText($runtimeScriptPath)
    $versionPattern = '\$defaultInterceptionVersion\s*=\s*"[^"]+"'
    if ([regex]::Matches($runtimeScript, $versionPattern).Count -ne 1) {
        throw "Could not uniquely locate defaultInterceptionVersion in prepare-native-runtime.ps1."
    }
    $runtimeScript = [regex]::Replace($runtimeScript, $versionPattern, ('$defaultInterceptionVersion = "' + $tag + '"'))

    $tablePattern = '(?ms)\$interceptionKnownArchiveHashes\s*=\s*@\{(?<body>.*?)\}'
    $tableMatch = [regex]::Match($runtimeScript, $tablePattern)
    if (-not $tableMatch.Success) {
        throw "Could not locate interceptionKnownArchiveHashes in prepare-native-runtime.ps1."
    }
    $hashes = @{}
    foreach ($entry in [regex]::Matches($tableMatch.Groups["body"].Value, '"(?<version>[^"]+)"\s*=\s*"(?<hash>[0-9a-fA-F]{64})"')) {
        $hashes[$entry.Groups["version"].Value] = $entry.Groups["hash"].Value.ToUpperInvariant()
    }
    $hashes[$tag] = $archiveHash.ToUpperInvariant()
    $hashLines = @($hashes.Keys | Sort-Object | ForEach-Object {
        '    "' + $_ + '" = "' + $hashes[$_] + '"'
    })
    $newTable = '$interceptionKnownArchiveHashes = @{' + "`n" + ($hashLines -join "`n") + "`n}"
    $runtimeScript = $runtimeScript.Substring(0, $tableMatch.Index) + $newTable + $runtimeScript.Substring($tableMatch.Index + $tableMatch.Length)

    $notice = [System.IO.File]::ReadAllText($noticePath)
    # Remove an older release line first so rerunning this task never duplicates it.
    $notice = [regex]::Replace($notice, '(?m)^Pinned release: .*\r?\n', '')
    $revisionPattern = '(?m)^Pinned revision: [0-9a-fA-F]{40}$'
    if ([regex]::Matches($notice, $revisionPattern).Count -ne 1) {
        throw "Could not uniquely locate the pinned Interception source revision in Interception-NOTICE.txt."
    }
    $notice = [regex]::Replace($notice, $revisionPattern, ("Pinned release: " + $tag + "`nPinned revision: " + $commit))

    # All downloads, format checks, and pin calculations succeeded; now update the tracked files.
    Update-RequiredText (Join-Path $sourceRoot "interception.c") ([System.IO.File]::ReadAllText($cPath))
    Update-RequiredText (Join-Path $sourceRoot "interception.h") ([System.IO.File]::ReadAllText($hPath))
    Update-RequiredText $runtimeScriptPath $runtimeScript
    Update-RequiredText $noticePath $notice

    Write-Host "[UPDATED] Vendored Interception C API: $tag ($commit)"
    Write-Host "[UPDATED] Runtime version pin: $tag"
    Write-Host "[PINNED] Release archive SHA-256: $archiveHash"
    Write-Host "Review the resulting source, version, checksum, and notice changes before committing them."
}
finally {
    Remove-Item -LiteralPath $tempRoot -Recurse -Force -ErrorAction SilentlyContinue
}

            }
        )
        if ($installerEntries.Count -ne 1) {
            $candidates = @(
                $archive.Entries | Where-Object {
                    [System.IO.Path]::GetFileName($_.FullName) -ieq "install-interception.exe"
                } | ForEach-Object { $_.FullName }
            )
            throw "Interception $tag must contain exactly one command-line installer. Candidates: $($candidates -join '; ')"
        }
        if ($installerEntries[0].Length -le 0 -or $installerEntries[0].Length -gt 32MB) {
            throw "Interception $tag installer has invalid size $($installerEntries[0].Length) bytes."
        }

        Copy-ZipEntryToFile $installerEntries[0] $temporaryInstaller
        Move-Item -LiteralPath $temporaryInstaller -Destination $installerPath -Force
        [System.IO.File]::WriteAllText($versionPath, "oblitum/Interception@$tag", $utf8NoBom)
    }
    finally {
        $archive.Dispose()
        Remove-Item -LiteralPath $temporaryInstaller -Force -ErrorAction SilentlyContinue
    }

    if (-not (Test-Path -LiteralPath $installerPath -PathType Leaf) -or
        -not (Test-Path -LiteralPath $versionPath -PathType Leaf)) {
        throw "Interception runtime preparation did not produce the installer and version marker."
    }
    Write-Host "Verified Interception runtime cache is ready ($tag)."
}

function Update-RequiredText([string] $Path, [string] $Content) {
    $temporary = $Path + ".update-" + [guid]::NewGuid().ToString("N")
    try {
        [System.IO.File]::WriteAllText($temporary, $Content, $utf8NoBom)
        Move-Item -LiteralPath $temporary -Destination $Path -Force
    }
    finally {
        Remove-Item -LiteralPath $temporary -Force -ErrorAction SilentlyContinue
    }
}

New-Item -ItemType Directory -Force -Path $tempRoot | Out-Null
try {
    if ([string]::IsNullOrWhiteSpace($Version)) {
        $release = Get-LatestStableRelease
    }
    else {
        $tag = $Version.Trim()
        if ($tag -notmatch '^[vV]') { $tag = "v$tag" }
        $release = Invoke-RestMethod -Method Get -Uri "https://api.github.com/repos/oblitum/Interception/releases/tags/$([uri]::EscapeDataString($tag))" -Headers (Get-GitHubHeaders "voice-to-text-interception-updater") -UseBasicParsing -TimeoutSec 30
        if ($release.draft -or $release.prerelease) {
            throw "Interception release '$tag' is a draft or prerelease."
        }
    }

    $tag = [string] $release.tag_name
    if ($tag -notmatch '^[vV]?\d+\.\d+\.\d+$') {
        throw "Unsupported Interception release tag '$tag'. Expected a semantic version."
    }
    if ($release.draft -or $release.prerelease) {
        throw "Interception release '$tag' is not a published stable release."
    }

    $commit = Resolve-ReleaseCommit $tag
    Write-Host "Updating vendored Interception source from oblitum/Interception@$tag ($commit)."

    $cPath = Join-Path $tempRoot "interception.c"
    $hPath = Join-Path $tempRoot "interception.h"
    $commitUrl = "https://raw.githubusercontent.com/oblitum/Interception/$commit/library"
    Invoke-WebRequest -Uri "$commitUrl/interception.c" -OutFile $cPath -UseBasicParsing -TimeoutSec 60
    Invoke-WebRequest -Uri "$commitUrl/interception.h" -OutFile $hPath -UseBasicParsing -TimeoutSec 60

    $cText = [System.IO.File]::ReadAllText($cPath)
    $hText = [System.IO.File]::ReadAllText($hPath)
    foreach ($symbol in @("interception_create_context", "interception_get_hardware_id", "interception_send", "interception_destroy_context")) {
        if (-not $cText.Contains($symbol)) {
            throw "Upstream Interception C source is missing required API implementation '$symbol'."
        }
    }
    foreach ($symbol in @("INTERCEPTION_STATIC", "InterceptionKeyStroke", "interception_create_context", "interception_send")) {
        if (-not $hText.Contains($symbol)) {
            throw "Upstream interception.h is missing required API declaration '$symbol'."
        }
    }
    if ($cText -notmatch '(?m)^\s*#include\s+"interception\.h"') {
        throw "Upstream Interception C source does not include interception.h as expected."
    }

    $asset = Get-ReleaseAsset $release "Interception.zip"
    $archivePath = Join-Path $tempRoot "Interception.zip"
    Invoke-WebRequest -Uri $asset.browser_download_url -OutFile $archivePath -UseBasicParsing -TimeoutSec 120
    $archiveHash = Get-AssetChecksum $release $asset $archivePath

    Add-Type -AssemblyName System.IO.Compression
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $archive = [System.IO.Compression.ZipFile]::OpenRead($archivePath)
    try {
        $installerEntries = @(
            $archive.Entries | Where-Object {
                $_.FullName.Replace("\\", "/") -match '(?i)(^|/)command line installer/install-interception\.exe$'
            }
        )
        if ($installerEntries.Count -ne 1 -or $installerEntries[0].Length -le 0 -or $installerEntries[0].Length -gt 32MB) {
            throw "Release $tag does not contain exactly one valid command line installer."
        }
    }
    finally {
        $archive.Dispose()
    }

    $runtimeScript = [System.IO.File]::ReadAllText($runtimeScriptPath)
    $versionPattern = '\$defaultInterceptionVersion\s*=\s*"[^"]+"'
    if ([regex]::Matches($runtimeScript, $versionPattern).Count -ne 1) {
        throw "Could not uniquely locate defaultInterceptionVersion in prepare-native-runtime.ps1."
    }
    $runtimeScript = [regex]::Replace($runtimeScript, $versionPattern, ('$defaultInterceptionVersion = "' + $tag + '"'))

    $tablePattern = '(?ms)\$interceptionKnownArchiveHashes\s*=\s*@\{(?<body>.*?)\}'
    $tableMatch = [regex]::Match($runtimeScript, $tablePattern)
    if (-not $tableMatch.Success) {
        throw "Could not locate interceptionKnownArchiveHashes in prepare-native-runtime.ps1."
    }
    $hashes = @{}
    foreach ($entry in [regex]::Matches($tableMatch.Groups["body"].Value, '"(?<version>[^"]+)"\s*=\s*"(?<hash>[0-9a-fA-F]{64})"')) {
        $hashes[$entry.Groups["version"].Value] = $entry.Groups["hash"].Value.ToUpperInvariant()
    }
    $hashes[$tag] = $archiveHash.ToUpperInvariant()
    $hashLines = @($hashes.Keys | Sort-Object | ForEach-Object {
        '    "' + $_ + '" = "' + $hashes[$_] + '"'
    })
    $newTable = '$interceptionKnownArchiveHashes = @{' + "`n" + ($hashLines -join "`n") + "`n}"
    $runtimeScript = $runtimeScript.Substring(0, $tableMatch.Index) + $newTable + $runtimeScript.Substring($tableMatch.Index + $tableMatch.Length)

    $notice = [System.IO.File]::ReadAllText($noticePath)
    # Remove an older release line first so rerunning this task never duplicates it.
    $notice = [regex]::Replace($notice, '(?m)^Pinned release: .*\r?\n', '')
    $revisionPattern = '(?m)^Pinned revision: [0-9a-fA-F]{40}$'
    if ([regex]::Matches($notice, $revisionPattern).Count -ne 1) {
        throw "Could not uniquely locate the pinned Interception source revision in Interception-NOTICE.txt."
    }
    $notice = [regex]::Replace($notice, $revisionPattern, ("Pinned release: " + $tag + "`nPinned revision: " + $commit))

    # All downloads, format checks, and pin calculations succeeded; now update the tracked files.
    Update-RequiredText (Join-Path $sourceRoot "interception.c") ([System.IO.File]::ReadAllText($cPath))
    Update-RequiredText (Join-Path $sourceRoot "interception.h") ([System.IO.File]::ReadAllText($hPath))
    Update-RequiredText $runtimeScriptPath $runtimeScript
    Update-RequiredText $noticePath $notice

    Write-Host "[UPDATED] Vendored Interception C API: $tag ($commit)"
    Write-Host "[UPDATED] Runtime version pin: $tag"
    Write-Host "[PINNED] Release archive SHA-256: $archiveHash"
    Write-Host "Review the resulting source, version, checksum, and notice changes before committing them."
}
finally {
    Remove-Item -LiteralPath $tempRoot -Recurse -Force -ErrorAction SilentlyContinue
}
