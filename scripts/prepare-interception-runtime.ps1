param([string] $Version = "v1.0.1", [string] $Sha256)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version Latest
$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$cacheRoot = Join-Path $repoRoot "backend/cache/native/windows/amd64"
$tempRoot = Join-Path ([System.IO.Path]::GetTempPath()) ("voice-to-text-winput-" + [guid]::NewGuid().ToString("N"))
$utf8NoBom = New-Object System.Text.UTF8Encoding -ArgumentList $false
$defaultVersion = "v1.0.1"
$defaultCommit = "513556e660893ca294b2e287143abb40a9170bb3"
$knownArchiveHashes = @{ "v1.0.1" = "AD038963D6413055765128B0B931F6E765147C9916DBA79E65D872B261F9AF10" }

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
function Get-GitHubHeaders {
    $headers = @{ Accept="application/vnd.github+json"; "X-GitHub-Api-Version"="2022-11-28"; "User-Agent"="voice-to-text-winput-runtime" }
    $token = $env:GH_TOKEN
    if ([string]::IsNullOrWhiteSpace($token)) { $token = $env:GITHUB_TOKEN }
    if (-not [string]::IsNullOrWhiteSpace($token)) { $headers.Authorization = "Bearer $($token.Trim())" }
    return $headers
}
function Resolve-SourceCommit([string] $Tag) {
    if ($Tag -eq $defaultVersion) { return $defaultCommit }
    $reference = Invoke-RestMethod -Method Get -Uri "https://api.github.com/repos/oblitum/Interception/git/ref/tags/$([uri]::EscapeDataString($Tag))" -Headers (Get-GitHubHeaders) -UseBasicParsing -TimeoutSec 30
    while ($reference.object.type -eq "tag") {
        $reference = Invoke-RestMethod -Method Get -Uri "https://api.github.com/repos/oblitum/Interception/git/tags/$($reference.object.sha)" -Headers (Get-GitHubHeaders) -UseBasicParsing -TimeoutSec 30
    }
    if ($reference.object.type -ne "commit" -or $reference.object.sha -notmatch '^[0-9a-fA-F]{40}$') { throw "Could not resolve Interception $Tag to an exact source commit." }
    return $reference.object.sha.ToLowerInvariant()
}
function Download-VerifiedAsset($Asset, [string] $Destination, [string] $ExpectedSha256) {
    if ((Test-Path -LiteralPath $Destination -PathType Leaf) -and (Get-Sha256 $Destination) -eq $ExpectedSha256) { return }
    $temporary = $Destination + ".download"
    try {
        Invoke-WebRequest -Uri $Asset -OutFile $temporary -UseBasicParsing -TimeoutSec 120
        $actual = Get-Sha256 $temporary
        if ($actual -ne $ExpectedSha256) { throw "Interception archive SHA-256 mismatch: got $actual, expected $ExpectedSha256." }
        Move-Item -LiteralPath $temporary -Destination $Destination -Force
    }
    finally { Remove-Item -LiteralPath $temporary -Force -ErrorAction SilentlyContinue }
}

$tag = $Version.Trim()
if (-not $tag.StartsWith("v", [System.StringComparison]::OrdinalIgnoreCase)) { $tag = "v$tag" }
if ($tag -notmatch '^v\d+\.\d+\.\d+$') { throw "Expected an exact Interception release tag such as v1.0.1." }
$expectedHash = $Sha256
if ([string]::IsNullOrWhiteSpace($expectedHash) -and $knownArchiveHashes.ContainsKey($tag)) { $expectedHash = $knownArchiveHashes[$tag] }
if ([string]::IsNullOrWhiteSpace($expectedHash) -or $expectedHash -notmatch '^[0-9a-fA-F]{64}$') { throw "No trusted SHA-256 pin is available for $tag. Supply -Sha256 after verifying the release archive." }
$expectedHash = $expectedHash.ToLowerInvariant()

New-Item -ItemType Directory -Force -Path $cacheRoot, $tempRoot | Out-Null
try {
    $releaseUrl = "https://github.com/oblitum/Interception/releases/download/$tag/Interception.zip"
    $archivePath = Join-Path $cacheRoot "interception-runtime.zip"
    $installerPath = Join-Path $cacheRoot "install-interception.exe"
    $dllPath = Join-Path $cacheRoot "interception.dll"
    $versionPath = Join-Path $cacheRoot "interception-version.txt"
    Write-Host "Preparing Interception $tag ($expectedHash)."
    Download-VerifiedAsset $releaseUrl $archivePath $expectedHash

    Add-Type -AssemblyName System.IO.Compression
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $archive = [System.IO.Compression.ZipFile]::OpenRead($archivePath)
    $temporaryInstaller = $installerPath + ".tmp"
    try {
        $matches = @($archive.Entries | Where-Object { $_.FullName.Replace("\", "/") -match '(?i)(^|/)command line installer/install-interception\.exe$' })
        if ($matches.Count -ne 1 -or $matches[0].Length -le 0 -or $matches[0].Length -gt 32MB) { throw "Interception $tag must contain exactly one valid command-line installer." }
        $input = $matches[0].Open()
        $output = [System.IO.File]::Open($temporaryInstaller, [System.IO.FileMode]::Create, [System.IO.FileAccess]::Write, [System.IO.FileShare]::None)
        try { $entryStream.CopyTo($output) } finally { $output.Dispose(); $input.Dispose() }
        Move-Item -LiteralPath $temporaryInstaller -Destination $installerPath -Force
    }
    finally { $archive.Dispose(); Remove-Item -LiteralPath $temporaryInstaller -Force -ErrorAction SilentlyContinue }

    $commit = Resolve-SourceCommit $tag
    $sourceUrl = "https://raw.githubusercontent.com/oblitum/Interception/$commit/library"
    $cPath = Join-Path $tempRoot "interception.c"
    $hPath = Join-Path $tempRoot "interception.h"
    Invoke-WebRequest -Uri "$sourceUrl/interception.c" -OutFile $cPath -UseBasicParsing -TimeoutSec 60
    Invoke-WebRequest -Uri "$sourceUrl/interception.h" -OutFile $hPath -UseBasicParsing -TimeoutSec 60
    $cText = [System.IO.File]::ReadAllText($cPath)
    $hText = [System.IO.File]::ReadAllText($hPath)
    foreach ($symbol in @("interception_create_context","interception_destroy_context","interception_is_keyboard","interception_send","interception_get_hardware_id")) {
        if (-not $cText.Contains($symbol)) { throw "Upstream source is missing required implementation '$symbol'." }
    }
    foreach ($symbol in @("INTERCEPTION_EXPORT","interception_create_context","interception_send")) {
        if (-not $hText.Contains($symbol)) { throw "Upstream header is missing required declaration '$symbol'." }
    }
    if ($cText -notmatch '(?m)^\s*#include\s+"interception\.h"') { throw "Upstream interception.c does not include interception.h as expected." }

    $temporaryDll = $dllPath + ".tmp"
    Remove-Item -LiteralPath $temporaryDll -Force -ErrorAction SilentlyContinue
    Write-Host "Building the x64 interception.dll required by github.com/rpdg/winput..."
    & clang.exe --target=x86_64-pc-windows-msvc -shared -fuse-ld=lld -DINTERCEPTION_EXPORT -I $tempRoot $cPath -o $temporaryDll -lkernel32
    if ($LASTEXITCODE -ne 0) { throw "clang failed to build interception.dll (exit code $LASTEXITCODE)." }
    if (-not (Test-Path -LiteralPath $temporaryDll -PathType Leaf)) { throw "clang did not produce interception.dll." }
    $dllBytes = [System.IO.File]::ReadAllBytes($temporaryDll)
    if ($dllBytes.Length -lt 4096 -or $dllBytes[0] -ne 0x4D -or $dllBytes[1] -ne 0x5A) { throw "The generated interception.dll is not a valid Windows PE image." }
    Move-Item -LiteralPath $temporaryDll -Destination $dllPath -Force
    [System.IO.File]::WriteAllText($versionPath, "oblitum/Interception@$tag ($commit)", $utf8NoBom)
    foreach ($required in @($archivePath,$installerPath,$dllPath,$versionPath)) {
        if (-not (Test-Path -LiteralPath $required -PathType Leaf)) { throw "Runtime preparation did not produce $required." }
    }
    Write-Host "Interception $tag runtime ready: installer, version marker, and winput-compatible DLL are cached under backend/cache/."
}
finally { Remove-Item -LiteralPath $tempRoot -Recurse -Force -ErrorAction SilentlyContinue }
