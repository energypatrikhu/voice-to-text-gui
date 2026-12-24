param(
    [string] $WhisperVersion,
    [string] $InterceptionVersion,
    [string] $InterceptionSha256
)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version Latest

$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$cacheRoot = Join-Path $repoRoot "backend/cache/native/windows/amd64"

$defaultWhisperVersion = "v1.9.6"
$defaultInterceptionVersion = "v1.0.1"
$sherpaOnnxVersion = "v1.13.8"
$sherpaModelsRelease = "tts-models"
$sherpaModelsCommit = "38ad05bdf8163e31275288d4e9945508d34cbf25"
$whisperModelRepository = "sarpba/whisper-hu-large-v3-turbo-finetuned-GGML"
$whisperModelRevision = "329967f"

$interceptionArchivePath = Join-Path $cacheRoot "interception-runtime.zip"
$interceptionVersionPath = Join-Path $cacheRoot "interception-version.txt"
$interceptionPath = Join-Path $cacheRoot "interception.dll"
$interceptionInstallerPath = Join-Path $cacheRoot "install-interception.exe"

$whisperArchivePath = Join-Path $cacheRoot "whisper-runtime.zip"
$whisperVersionPath = Join-Path $cacheRoot "whisper-runtime-version.txt"

$interceptionKnownArchiveHashes = @{
    "v1.0.1" = "AD038963D6413055765128B0B931F6E765147C9916DBA79E65D872B261F9AF10"
}
$utf8NoBom = New-Object System.Text.UTF8Encoding -ArgumentList $false

function Resolve-VersionSelector([string] $Value, [string] $EnvironmentValue, [string] $DefaultValue) {
    $selected = $DefaultValue
    if (-not [string]::IsNullOrWhiteSpace($EnvironmentValue)) {
        $selected = $EnvironmentValue.Trim()
    }
    if (-not [string]::IsNullOrWhiteSpace($Value)) {
        $selected = $Value.Trim()
    }
    if ($selected -eq "latest") {
        throw "Dynamic latest-version downloads are disabled. Use an exact published release tag instead."
    }
    return $selected
}

$WhisperVersion = Resolve-VersionSelector $WhisperVersion $env:WHISPER_VERSION $defaultWhisperVersion
$InterceptionVersion = Resolve-VersionSelector $InterceptionVersion $env:INTERCEPTION_VERSION $defaultInterceptionVersion
if ([string]::IsNullOrWhiteSpace($InterceptionSha256)) {
    $InterceptionSha256 = $env:INTERCEPTION_SHA256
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

function Get-GitHubRelease([string] $Owner, [string] $Repository, [string] $Version) {
    $baseUrl = "https://api.github.com/repos/$Owner/$Repository/releases"
    $tag = $Version
    if (-not $tag.StartsWith("v", [System.StringComparison]::OrdinalIgnoreCase)) {
        $tag = "v$tag"
    }
    $uri = "$baseUrl/tags/$([uri]::EscapeDataString($tag))"

    $headers = @{
        Accept = "application/vnd.github+json"
        "X-GitHub-Api-Version" = "2022-11-28"
        "User-Agent" = "voice-to-text-gui-runtime-preparer"
    }

    try {
        $release = Invoke-RestMethod -Method Get -Uri $uri -Headers $headers -UseBasicParsing -TimeoutSec 30
    }
    catch {
        throw "Could not resolve $Owner/$Repository release '$Version' from GitHub: $($_.Exception.Message)"
    }

    if ($release.draft -or $release.prerelease) {
        throw "Release $Owner/$Repository@$($release.tag_name) is a draft or prerelease; only published stable releases are accepted."
    }
    if ([string]::IsNullOrWhiteSpace($release.tag_name)) {
        throw "GitHub returned a release without a tag for $Owner/$Repository."
    }

    return $release
}

function Get-LatestStableGitHubRelease([string] $Owner, [string] $Repository) {
    $uri = "https://api.github.com/repos/$Owner/$Repository/releases?per_page=100"
    $headers = @{
        Accept = "application/vnd.github+json"
        "X-GitHub-Api-Version" = "2022-11-28"
        "User-Agent" = "voice-to-text-gui-runtime-update-check"
    }

    $releases = Invoke-RestMethod -Method Get -Uri $uri -Headers $headers -UseBasicParsing -TimeoutSec 30
    $stable = @(
        $releases | Where-Object {
            -not $_.draft -and -not $_.prerelease -and
            $_.tag_name -match '^[vV]?\d+\.\d+\.\d+
    $assetMatches = @($Release.assets | Where-Object { $_.name -eq $Name })
    if ($assetMatches.Count -ne 1) {
        throw "Release $($Release.tag_name) must contain exactly one '$Name' asset; found $($assetMatches.Count)."
    }
    if ([string]::IsNullOrWhiteSpace($assetMatches[0].browser_download_url)) {
        throw "Release asset '$Name' has no browser download URL."
    }
    return $assetMatches[0]
}

function Get-ReleaseAssetSha256($Release, $Asset, [string] $Override, [string] $Fallback) {
    if (-not [string]::IsNullOrWhiteSpace($Override)) {
        if ($Override -notmatch '^[0-9a-fA-F]{64}$') {
            throw "A SHA-256 override must contain exactly 64 hexadecimal characters."
        }
        return $Override.ToLowerInvariant()
    }

    $digestProperty = $Asset.PSObject.Properties["digest"]
    if ($null -ne $digestProperty -and $digestProperty.Value -match '^sha256:([0-9a-fA-F]{64})$') {
        return $Matches[1].ToLowerInvariant()
    }

    $checksumAssets = @($Release.assets | Where-Object { $_.name -eq "SHA256SUMS.txt" })
    if ($checksumAssets.Count -eq 1) {
        $checksumPath = Join-Path $cacheRoot ("checksums-" + [guid]::NewGuid().ToString("N") + ".txt")
        try {
            Invoke-WebRequest -Uri $checksumAssets[0].browser_download_url -OutFile $checksumPath -UseBasicParsing
            $checksums = Get-Content -LiteralPath $checksumPath -Raw
            $assetNamePattern = [regex]::Escape($Asset.name)
            $match = [regex]::Match($checksums, "(?im)^\s*([0-9a-f]{64})\s+\*?$assetNamePattern\s*$")
            if ($match.Success) {
                return $match.Groups[1].Value.ToLowerInvariant()
            }
        }
        finally {
            Remove-Item -LiteralPath $checksumPath -Force -ErrorAction SilentlyContinue
        }
    }

    if (-not [string]::IsNullOrWhiteSpace($Fallback)) {
        return $Fallback.ToLowerInvariant()
    }

    throw "GitHub did not publish a SHA-256 digest or checksum entry for '$($Asset.name)' in release $($Release.tag_name). Supply an explicit checksum to use this release."
}

function Download-VerifiedAsset($Asset, [string] $Destination, [string] $ExpectedSha256) {
    if ((Test-Path -LiteralPath $Destination -PathType Leaf) -and
        (Get-Sha256 $Destination) -eq $ExpectedSha256) {
        return
    }

    $temporary = $Destination + ".download"
    try {
        Write-Host "Downloading $($Asset.name)..."
        Invoke-WebRequest -Uri $Asset.browser_download_url -OutFile $temporary -UseBasicParsing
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

function Copy-ZipEntryToFile($Entry, [string] $Destination) {
    $input = $null
    $output = $null
    try {
        $input = $Entry.Open()
        $output = [System.IO.File]::Open(
            $Destination,
            [System.IO.FileMode]::Create,
            [System.IO.FileAccess]::Write,
            [System.IO.FileShare]::None
        )
        $input.CopyTo($output)
    }
    finally {
        if ($null -ne $output) {
            $output.Dispose()
        }
        if ($null -ne $input) {
            $input.Dispose()
        }
    }
}

function Ensure-InterceptionAssets {
    $release = Get-GitHubRelease "oblitum" "Interception" $InterceptionVersion
    $asset = Get-ReleaseAsset $release "Interception.zip"
    $fallbackHash = $null
    if ($interceptionKnownArchiveHashes.ContainsKey($release.tag_name)) {
        $fallbackHash = $interceptionKnownArchiveHashes[$release.tag_name]
    }
    $expectedHash = Get-ReleaseAssetSha256 $release $asset $InterceptionSha256 $fallbackHash
    $version = "oblitum/Interception@$($release.tag_name)"

    Download-VerifiedAsset $asset $interceptionArchivePath $expectedHash

    Add-Type -AssemblyName System.IO.Compression
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $archive = [System.IO.Compression.ZipFile]::OpenRead($interceptionArchivePath)
    $temporaryDLL = $interceptionPath + ".tmp"
    $temporaryInstaller = $interceptionInstallerPath + ".tmp"
    try {
        $dllEntries = @(
            $archive.Entries | Where-Object {
                $_.FullName.Replace("\", "/") -match '(?i)(^|/)(x64|amd64)/interception\.dll$'
            }
        )
        if ($dllEntries.Count -ne 1) {
            throw "Interception $($release.tag_name) must contain exactly one x64 interception.dll; found $($dllEntries.Count)."
        }

        # The release ZIP may include an extra top-level folder. Match the
        # installer by its known command-line installer directory and filename.
        $installerEntryPattern = '(?i)(^|/)command line installer/install-interception\.exe$'
        $installerEntries = @(
            $archive.Entries | Where-Object {
                $_.FullName.Replace("\", "/") -match $installerEntryPattern
            }
        )
        if ($installerEntries.Count -ne 1) {
            $installerCandidates = @(
                $archive.Entries | Where-Object {
                    [System.IO.Path]::GetFileName($_.FullName) -ieq "install-interception.exe"
                } | ForEach-Object { $_.FullName }
            )
            throw "Interception $($release.tag_name) must contain exactly one command line installer. Installer candidates: $($installerCandidates -join '; ')"
        }
        if ($installerEntries[0].Length -le 0 -or $installerEntries[0].Length -gt 32MB) {
            throw "The Interception $($release.tag_name) command line installer has an invalid size: $($installerEntries[0].Length) bytes."
        }

        Copy-ZipEntryToFile $dllEntries[0] $temporaryDLL
        Copy-ZipEntryToFile $installerEntries[0] $temporaryInstaller
        Move-Item -LiteralPath $temporaryDLL -Destination $interceptionPath -Force
        Move-Item -LiteralPath $temporaryInstaller -Destination $interceptionInstallerPath -Force
        [System.IO.File]::WriteAllText($interceptionVersionPath, $version, $utf8NoBom)
        Write-Host "Cached verified Interception $($release.tag_name) DLL and matching driver installer."
    }
    finally {
        $archive.Dispose()
        Remove-Item -LiteralPath $temporaryDLL -Force -ErrorAction SilentlyContinue
        Remove-Item -LiteralPath $temporaryInstaller -Force -ErrorAction SilentlyContinue
    }
}

function Test-WhisperRuntimeArchive([string] $Path) {
    Add-Type -AssemblyName System.IO.Compression
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $archive = [System.IO.Compression.ZipFile]::OpenRead($Path)
    try {
        $names = @($archive.Entries | ForEach-Object { [System.IO.Path]::GetFileName($_.FullName) })
        $required = @(
            "whisper-server.exe",
            "whisper.dll",
            "ggml.dll",
            "ggml-base.dll",
            "ggml-vulkan.dll",
            "SDL2.dll",
            "LICENSE",
            "LICENSE-SDL2.txt"
        )
        $missing = @($required | Where-Object { $names -notcontains $_ })
        if ($missing.Count -gt 0) {
            throw "The prebuilt Whisper archive is missing required files: $($missing -join ', ')."
        }
        if (-not ($names | Where-Object { $_ -match '^ggml-cpu-.+\.dll$' })) {
            throw "The prebuilt Whisper archive has no runtime-dispatched ggml-cpu-*.dll backend."
        }
    }
    finally {
        $archive.Dispose()
    }
}

function Ensure-WhisperRuntime {
    $release = Get-GitHubRelease "li-ruijie" "whisper-cpp-win-vulkan" $WhisperVersion
    $asset = Get-ReleaseAsset $release "whisper-bin-win-vulkan-x64.zip"
    $expectedHash = Get-ReleaseAssetSha256 $release $asset "" ""
    $version = "li-ruijie/whisper-cpp-win-vulkan@$($release.tag_name)"

    Download-VerifiedAsset $asset $whisperArchivePath $expectedHash
    Test-WhisperRuntimeArchive $whisperArchivePath
    [System.IO.File]::WriteAllText($whisperVersionPath, $version, $utf8NoBom)
    Write-Host "Cached verified prebuilt whisper.cpp runtime $($release.tag_name)."
}

New-Item -ItemType Directory -Force -Path $cacheRoot | Out-Null

# Update checks run during build/runtime preparation, never in the application.
Show-PinnedReleaseUpdateStatus "li-ruijie" "whisper-cpp-win-vulkan" $WhisperVersion
Show-PinnedReleaseUpdateStatus "oblitum" "Interception" $InterceptionVersion
Show-PinnedReleaseUpdateStatus "k2-fsa" "sherpa-onnx" $sherpaOnnxVersion
Show-PinnedGitTagUpdateStatus "k2-fsa" "sherpa-onnx" $sherpaModelsRelease $sherpaModelsCommit
Show-PinnedHuggingFaceModelUpdateStatus $whisperModelRepository $whisperModelRevision

Ensure-InterceptionAssets
Ensure-WhisperRuntime

foreach ($requiredPath in @(
    $interceptionPath,
    $interceptionInstallerPath,
    $interceptionVersionPath,
    $whisperArchivePath,
    $whisperVersionPath
)) {
    if (-not (Test-Path -LiteralPath $requiredPath -PathType Leaf)) {
        throw "Native runtime preparation did not produce required asset: $requiredPath"
    }
}

Write-Host "Native runtime cache is ready (Interception $((Get-Content -LiteralPath $interceptionVersionPath -Raw).Trim()); Whisper $((Get-Content -LiteralPath $whisperVersionPath -Raw).Trim()))."

        } | ForEach-Object {
            $tag = $_.tag_name -replace '^[vV]', ''
            [pscustomobject]@{
                Release = $_
                Version = [version]::Parse($tag)
            }
        } | Sort-Object -Property Version -Descending
    )

    if ($stable.Count -eq 0) {
        throw "No published stable semantic-version release was found for $Owner/$Repository."
    }
    return $stable[0].Release
}

function Show-PinnedReleaseUpdateStatus([string] $Owner, [string] $Repository, [string] $PinnedTag) {
    try {
        $latest = Get-LatestStableGitHubRelease $Owner $Repository
        $pinnedVersion = [version]::Parse(($PinnedTag -replace '^[vV]', ''))
        $latestVersion = [version]::Parse(($latest.tag_name -replace '^[vV]', ''))

        if ($latestVersion -gt $pinnedVersion) {
            Write-Host "[UPDATE AVAILABLE] $Owner/$Repository is pinned to $PinnedTag; latest stable is $($latest.tag_name)." -ForegroundColor Yellow
            Write-Host "  Release: $($latest.html_url)"
            Write-Host "  Update the version pin explicitly; this build will keep using $PinnedTag."
        }
        elseif ($latestVersion -eq $pinnedVersion) {
            Write-Host "[UP TO DATE] $Owner/$Repository is pinned to latest stable $PinnedTag."
        }
        else {
            Write-Host "[PINNED VERSION IS NEWER] $Owner/$Repository pin $PinnedTag is newer than the latest stable release $($latest.tag_name)."
        }
    }
    catch {
        Write-Warning "Could not check stable updates for $Owner/$Repository; the pinned version $PinnedTag will still be used. $($_.Exception.Message)"
    }
}

function Show-PinnedGitTagUpdateStatus([string] $Owner, [string] $Repository, [string] $Tag, [string] $PinnedCommit) {
    try {
        $uri = "https://api.github.com/repos/$Owner/$Repository/git/ref/tags/$([uri]::EscapeDataString($Tag))"
        $headers = @{
            Accept = "application/vnd.github+json"
            "X-GitHub-Api-Version" = "2022-11-28"
            "User-Agent" = "voice-to-text-gui-model-update-check"
        }
        $reference = Invoke-RestMethod -Method Get -Uri $uri -Headers $headers -UseBasicParsing -TimeoutSec 30
        $currentCommit = $reference.object.sha
        if ($currentCommit -ne $PinnedCommit) {
            Write-Host "[MODEL ASSET UPDATE AVAILABLE] $Owner/$Repository tag '$Tag' now points to $currentCommit; pinned commit is $PinnedCommit." -ForegroundColor Yellow
            Write-Host "  Review the upstream model assets and their SHA-256 digests before changing the pin."
        }
        else {
            Write-Host "[MODEL ASSETS UP TO DATE] $Owner/$Repository '$Tag' still points to pinned commit $PinnedCommit."
        }
    }
    catch {
        Write-Warning "Could not check the pinned model tag $Owner/$Repository '$Tag'; existing asset pins will still be used. $($_.Exception.Message)"
    }
}

function Show-PinnedHuggingFaceModelUpdateStatus([string] $Repository, [string] $PinnedRevision) {
    try {
        $uri = "https://huggingface.co/api/models/$Repository"
        $headers = @{
            Accept = "application/json"
            "User-Agent" = "voice-to-text-gui-model-update-check"
        }
        $model = Invoke-RestMethod -Method Get -Uri $uri -Headers $headers -UseBasicParsing -TimeoutSec 30
        $currentRevision = [string] $model.sha
        if ([string]::IsNullOrWhiteSpace($currentRevision)) {
            throw "Hugging Face did not return a model repository revision."
        }

        if ($currentRevision.StartsWith($PinnedRevision, [System.StringComparison]::OrdinalIgnoreCase)) {
            Write-Host "[MODEL UP TO DATE] Hugging Face $Repository is still at pinned revision $PinnedRevision."
        }
        else {
            Write-Host "[MODEL UPDATE AVAILABLE] Hugging Face $Repository has revision $currentRevision; pinned revision is $PinnedRevision." -ForegroundColor Yellow
            Write-Host "  Review the model file size and SHA-256 before changing the model pin."
        }
    }
    catch {
        Write-Warning "Could not check the pinned Hugging Face model revision for $Repository; the existing model pin will still be used. $($_.Exception.Message)"
    }
}

function Get-ReleaseAsset($Release, [string] $Name) {
    $assetMatches = @($Release.assets | Where-Object { $_.name -eq $Name })
    if ($assetMatches.Count -ne 1) {
        throw "Release $($Release.tag_name) must contain exactly one '$Name' asset; found $($assetMatches.Count)."
    }
    if ([string]::IsNullOrWhiteSpace($assetMatches[0].browser_download_url)) {
        throw "Release asset '$Name' has no browser download URL."
    }
    return $assetMatches[0]
}

function Get-ReleaseAssetSha256($Release, $Asset, [string] $Override, [string] $Fallback) {
    if (-not [string]::IsNullOrWhiteSpace($Override)) {
        if ($Override -notmatch '^[0-9a-fA-F]{64}$') {
            throw "A SHA-256 override must contain exactly 64 hexadecimal characters."
        }
        return $Override.ToLowerInvariant()
    }

    $digestProperty = $Asset.PSObject.Properties["digest"]
    if ($null -ne $digestProperty -and $digestProperty.Value -match '^sha256:([0-9a-fA-F]{64})$') {
        return $Matches[1].ToLowerInvariant()
    }

    $checksumAssets = @($Release.assets | Where-Object { $_.name -eq "SHA256SUMS.txt" })
    if ($checksumAssets.Count -eq 1) {
        $checksumPath = Join-Path $cacheRoot ("checksums-" + [guid]::NewGuid().ToString("N") + ".txt")
        try {
            Invoke-WebRequest -Uri $checksumAssets[0].browser_download_url -OutFile $checksumPath -UseBasicParsing
            $checksums = Get-Content -LiteralPath $checksumPath -Raw
            $assetNamePattern = [regex]::Escape($Asset.name)
            $match = [regex]::Match($checksums, "(?im)^\s*([0-9a-f]{64})\s+\*?$assetNamePattern\s*$")
            if ($match.Success) {
                return $match.Groups[1].Value.ToLowerInvariant()
            }
        }
        finally {
            Remove-Item -LiteralPath $checksumPath -Force -ErrorAction SilentlyContinue
        }
    }

    if (-not [string]::IsNullOrWhiteSpace($Fallback)) {
        return $Fallback.ToLowerInvariant()
    }

    throw "GitHub did not publish a SHA-256 digest or checksum entry for '$($Asset.name)' in release $($Release.tag_name). Supply an explicit checksum to use this release."
}

function Download-VerifiedAsset($Asset, [string] $Destination, [string] $ExpectedSha256) {
    if ((Test-Path -LiteralPath $Destination -PathType Leaf) -and
        (Get-Sha256 $Destination) -eq $ExpectedSha256) {
        return
    }

    $temporary = $Destination + ".download"
    try {
        Write-Host "Downloading $($Asset.name)..."
        Invoke-WebRequest -Uri $Asset.browser_download_url -OutFile $temporary -UseBasicParsing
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

function Copy-ZipEntryToFile($Entry, [string] $Destination) {
    $input = $null
    $output = $null
    try {
        $input = $Entry.Open()
        $output = [System.IO.File]::Open(
            $Destination,
            [System.IO.FileMode]::Create,
            [System.IO.FileAccess]::Write,
            [System.IO.FileShare]::None
        )
        $input.CopyTo($output)
    }
    finally {
        if ($null -ne $output) {
            $output.Dispose()
        }
        if ($null -ne $input) {
            $input.Dispose()
        }
    }
}

function Ensure-InterceptionAssets {
    $release = Get-GitHubRelease "oblitum" "Interception" $InterceptionVersion
    $asset = Get-ReleaseAsset $release "Interception.zip"
    $fallbackHash = $null
    if ($interceptionKnownArchiveHashes.ContainsKey($release.tag_name)) {
        $fallbackHash = $interceptionKnownArchiveHashes[$release.tag_name]
    }
    $expectedHash = Get-ReleaseAssetSha256 $release $asset $InterceptionSha256 $fallbackHash
    $version = "oblitum/Interception@$($release.tag_name)"

    Download-VerifiedAsset $asset $interceptionArchivePath $expectedHash

    Add-Type -AssemblyName System.IO.Compression
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $archive = [System.IO.Compression.ZipFile]::OpenRead($interceptionArchivePath)
    $temporaryDLL = $interceptionPath + ".tmp"
    $temporaryInstaller = $interceptionInstallerPath + ".tmp"
    try {
        $dllEntries = @(
            $archive.Entries | Where-Object {
                $_.FullName.Replace("\", "/") -match '(?i)(^|/)(x64|amd64)/interception\.dll$'
            }
        )
        if ($dllEntries.Count -ne 1) {
            throw "Interception $($release.tag_name) must contain exactly one x64 interception.dll; found $($dllEntries.Count)."
        }

        # The release ZIP may include an extra top-level folder. Match the
        # installer by its known command-line installer directory and filename.
        $installerEntryPattern = '(?i)(^|/)command line installer/install-interception\.exe$'
        $installerEntries = @(
            $archive.Entries | Where-Object {
                $_.FullName.Replace("\", "/") -match $installerEntryPattern
            }
        )
        if ($installerEntries.Count -ne 1) {
            $installerCandidates = @(
                $archive.Entries | Where-Object {
                    [System.IO.Path]::GetFileName($_.FullName) -ieq "install-interception.exe"
                } | ForEach-Object { $_.FullName }
            )
            throw "Interception $($release.tag_name) must contain exactly one command line installer. Installer candidates: $($installerCandidates -join '; ')"
        }
        if ($installerEntries[0].Length -le 0 -or $installerEntries[0].Length -gt 32MB) {
            throw "The Interception $($release.tag_name) command line installer has an invalid size: $($installerEntries[0].Length) bytes."
        }

        Copy-ZipEntryToFile $dllEntries[0] $temporaryDLL
        Copy-ZipEntryToFile $installerEntries[0] $temporaryInstaller
        Move-Item -LiteralPath $temporaryDLL -Destination $interceptionPath -Force
        Move-Item -LiteralPath $temporaryInstaller -Destination $interceptionInstallerPath -Force
        [System.IO.File]::WriteAllText($interceptionVersionPath, $version, $utf8NoBom)
        Write-Host "Cached verified Interception $($release.tag_name) DLL and matching driver installer."
    }
    finally {
        $archive.Dispose()
        Remove-Item -LiteralPath $temporaryDLL -Force -ErrorAction SilentlyContinue
        Remove-Item -LiteralPath $temporaryInstaller -Force -ErrorAction SilentlyContinue
    }
}

function Test-WhisperRuntimeArchive([string] $Path) {
    Add-Type -AssemblyName System.IO.Compression
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $archive = [System.IO.Compression.ZipFile]::OpenRead($Path)
    try {
        $names = @($archive.Entries | ForEach-Object { [System.IO.Path]::GetFileName($_.FullName) })
        $required = @(
            "whisper-server.exe",
            "whisper.dll",
            "ggml.dll",
            "ggml-base.dll",
            "ggml-vulkan.dll",
            "SDL2.dll",
            "LICENSE",
            "LICENSE-SDL2.txt"
        )
        $missing = @($required | Where-Object { $names -notcontains $_ })
        if ($missing.Count -gt 0) {
            throw "The prebuilt Whisper archive is missing required files: $($missing -join ', ')."
        }
        if (-not ($names | Where-Object { $_ -match '^ggml-cpu-.+\.dll$' })) {
            throw "The prebuilt Whisper archive has no runtime-dispatched ggml-cpu-*.dll backend."
        }
    }
    finally {
        $archive.Dispose()
    }
}

function Ensure-WhisperRuntime {
    $release = Get-GitHubRelease "li-ruijie" "whisper-cpp-win-vulkan" $WhisperVersion
    $asset = Get-ReleaseAsset $release "whisper-bin-win-vulkan-x64.zip"
    $expectedHash = Get-ReleaseAssetSha256 $release $asset "" ""
    $version = "li-ruijie/whisper-cpp-win-vulkan@$($release.tag_name)"

    Download-VerifiedAsset $asset $whisperArchivePath $expectedHash
    Test-WhisperRuntimeArchive $whisperArchivePath
    [System.IO.File]::WriteAllText($whisperVersionPath, $version, $utf8NoBom)
    Write-Host "Cached verified prebuilt whisper.cpp runtime $($release.tag_name)."
}

New-Item -ItemType Directory -Force -Path $cacheRoot | Out-Null
Ensure-InterceptionAssets
Ensure-WhisperRuntime

foreach ($requiredPath in @(
    $interceptionPath,
    $interceptionInstallerPath,
    $interceptionVersionPath,
    $whisperArchivePath,
    $whisperVersionPath
)) {
    if (-not (Test-Path -LiteralPath $requiredPath -PathType Leaf)) {
        throw "Native runtime preparation did not produce required asset: $requiredPath"
    }
}

Write-Host "Native runtime cache is ready (Interception $((Get-Content -LiteralPath $interceptionVersionPath -Raw).Trim()); Whisper $((Get-Content -LiteralPath $whisperVersionPath -Raw).Trim()))."
