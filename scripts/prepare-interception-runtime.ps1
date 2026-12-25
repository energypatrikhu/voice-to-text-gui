param([string] $Version = "v1.0.1", [string] $Sha256)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version Latest

$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$cacheRoot = Join-Path $repoRoot "backend/cache/native/windows/amd64"
$tempRoot = Join-Path ([System.IO.Path]::GetTempPath()) ("voice-to-text-interception-" + [guid]::NewGuid().ToString("N"))
$utf8NoBom = New-Object System.Text.UTF8Encoding -ArgumentList $false

$releaseHashes = @{
    "v1.0.1" = "AD038963D6413055765128B0B931F6E765147C9916DBA79E65D872B261F9AF10"
}
$dllSha256 = "AB88164C11B1B48488772D4C3BFAA4509D5B0AE9DBC5A691DC4F96F0260443C8"
$installerSha256 = "E137863A79DA797F08E7A137280FF2A123809044A888FD75CE9C973198915ABE"

function Get-Sha256([string] $Path) {
    $algorithm = [System.Security.Cryptography.SHA256]::Create()
    $stream = $null
    try {
        $stream = [System.IO.File]::OpenRead($Path)
        return [BitConverter]::ToString($algorithm.ComputeHash($stream)).Replace("-", "").ToLowerInvariant()
    }
    finally {
        if ($null -ne $stream) { $stream.Dispose() }
        $algorithm.Dispose()
    }
}

function Download-VerifiedAsset([string] $Url, [string] $Destination, [string] $ExpectedSha256) {
    Invoke-WebRequest -Uri $Url -OutFile $Destination -UseBasicParsing -TimeoutSec 120
    $actual = Get-Sha256 $Destination
    if ($actual -ne $ExpectedSha256.ToLowerInvariant()) {
        throw "Interception release archive SHA-256 mismatch: got $actual, expected $ExpectedSha256."
    }
}

function Extract-VerifiedEntry($Entry, [string] $Destination, [string] $ExpectedSha256, [int64] $MaximumLength) {
    if ($Entry.Length -le 0 -or $Entry.Length -gt $MaximumLength) {
        throw "Interception archive entry '$($Entry.FullName)' has an invalid size: $($Entry.Length)."
    }

    if ((Test-Path -LiteralPath $Destination -PathType Leaf) -and (Get-Sha256 $Destination) -eq $ExpectedSha256.ToLowerInvariant()) {
        return
    }

    $temporary = $Destination + ".tmp"
    $entryStream = $null
    $output = $null
    try {
        $entryStream = $Entry.Open()
        $output = [System.IO.File]::Open($temporary, [System.IO.FileMode]::Create, [System.IO.FileAccess]::Write, [System.IO.FileShare]::None)
        $entryStream.CopyTo($output)
        $output.Flush()
    }
    finally {
        if ($null -ne $output) { $output.Dispose() }
        if ($null -ne $entryStream) { $entryStream.Dispose() }
    }

    try {
        if ((Get-Item -LiteralPath $temporary).Length -ne $Entry.Length) {
            throw "Interception archive entry '$($Entry.FullName)' was extracted with an unexpected size."
        }
        $actual = Get-Sha256 $temporary
        if ($actual -ne $ExpectedSha256.ToLowerInvariant()) {
            throw "Interception file SHA-256 mismatch for '$($Entry.FullName)': got $actual, expected $ExpectedSha256."
        }
        Move-Item -LiteralPath $temporary -Destination $Destination -Force
    }
    finally {
        Remove-Item -LiteralPath $temporary -Force -ErrorAction SilentlyContinue
    }
}

function Test-X64Pe([string] $Path) {
    $stream = [System.IO.File]::OpenRead($Path)
    $reader = New-Object System.IO.BinaryReader -ArgumentList $stream
    try {
        if ($stream.Length -lt 128) { return $false }
        $stream.Position = 0x3C
        $peOffset = $reader.ReadInt32()
        if ($peOffset -lt 64 -or ($peOffset + 6) -gt $stream.Length) { return $false }
        $stream.Position = $peOffset
        return ($reader.ReadUInt32() -eq 0x00004550 -and $reader.ReadUInt16() -eq 0x8664)
    }
    finally {
        $reader.Dispose()
        $stream.Dispose()
    }
}

$tag = $Version.Trim()
if (-not $tag.StartsWith("v", [System.StringComparison]::OrdinalIgnoreCase)) { $tag = "v$tag" }
if ($tag -notmatch '^v\d+\.\d+\.\d+$') { throw "Expected an exact Interception release tag such as v1.0.1." }

$expectedArchiveSha256 = $Sha256
if ([string]::IsNullOrWhiteSpace($expectedArchiveSha256) -and $releaseHashes.ContainsKey($tag)) {
    $expectedArchiveSha256 = $releaseHashes[$tag]
}
if ([string]::IsNullOrWhiteSpace($expectedArchiveSha256) -or $expectedArchiveSha256 -notmatch '^[0-9a-fA-F]{64}$') {
    throw "No trusted SHA-256 pin is available for $tag. Supply -Sha256 after verifying the official release archive."
}

New-Item -ItemType Directory -Force -Path $cacheRoot, $tempRoot | Out-Null
try {
    $archivePath = Join-Path $tempRoot "Interception.zip"
    $installerPath = Join-Path $cacheRoot "install-interception.exe"
    $dllPath = Join-Path $cacheRoot "interception.dll"
    $versionPath = Join-Path $cacheRoot "interception-version.txt"
    $releaseUrl = "https://github.com/oblitum/Interception/releases/download/$tag/Interception.zip"

    Write-Host "Downloading official oblitum/Interception $tag release."
    Download-VerifiedAsset $releaseUrl $archivePath $expectedArchiveSha256

    Add-Type -AssemblyName System.IO.Compression
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $archive = [System.IO.Compression.ZipFile]::OpenRead($archivePath)
    try {
        $dllEntries = @($archive.Entries | Where-Object {
            $_.FullName.Replace("\", "/") -match '(?i)(^|/)Interception/library/x64/interception\.dll$'
        })
        $installerEntries = @($archive.Entries | Where-Object {
            $_.FullName.Replace("\", "/") -match '(?i)(^|/)command line installer/install-interception\.exe$'
        })

        if ($dllEntries.Count -ne 1) {
            throw "Interception $tag must contain exactly one library/x64/interception.dll entry."
        }
        if ($installerEntries.Count -ne 1) {
            throw "Interception $tag must contain exactly one command line installer/install-interception.exe entry."
        }

        Extract-VerifiedEntry $dllEntries[0] $dllPath $dllSha256 16MB
        Extract-VerifiedEntry $installerEntries[0] $installerPath $installerSha256 32MB
    }
    finally {
        $archive.Dispose()
    }

    if (-not (Test-X64Pe $dllPath)) {
        throw "The downloaded interception.dll is not a valid x64 Windows PE image."
    }

    [System.IO.File]::WriteAllText($versionPath, "oblitum/Interception@$tag (official release)", $utf8NoBom)
    Remove-Item -LiteralPath (Join-Path $cacheRoot "interception-runtime.zip") -Force -ErrorAction SilentlyContinue

    foreach ($required in @($installerPath, $dllPath, $versionPath)) {
        if (-not (Test-Path -LiteralPath $required -PathType Leaf)) {
            throw "Runtime preparation did not produce $required."
        }
    }

    Write-Host "Interception $tag ready: official x64 DLL and driver installer extracted and verified."
}
finally {
    Remove-Item -LiteralPath $tempRoot -Recurse -Force -ErrorAction SilentlyContinue
}
