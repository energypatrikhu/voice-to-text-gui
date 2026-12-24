$ErrorActionPreference = "Stop"
Set-StrictMode -Version Latest

$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$cacheRoot = Join-Path $repoRoot "backend/cache/native/windows/amd64"
$interceptionPath = Join-Path $cacheRoot "interception.dll"
$whisperArchivePath = Join-Path $cacheRoot "whisper-runtime.zip"

$interceptionArchiveUrl = "https://github.com/oblitum/Interception/releases/download/v1.0.1/Interception.zip"
$interceptionArchiveSha256 = "AD038963D6413055765128B0B931F6E765147C9916DBA79E65D872B261F9AF10"
$interceptionDllSha256 = "AB88164C11B1B48488772D4C3BFAA4509D5B0AE9DBC5A691DC4F96F0260443C8"

$whisperRuntimeVersion = "whisper.cpp-v1.9.6-vulkan-win-x64"
$whisperArchiveUrl = "https://github.com/li-ruijie/whisper-cpp-win-vulkan/releases/download/v1.9.6/whisper-bin-win-vulkan-x64.zip"
$whisperArchiveSha256 = "381ca61dfc5835c9dc8414caf38795120954c6fb3207f7436cd66d932efb5ddb"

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

function Ensure-InterceptionDLL {
    if ((Test-Path -LiteralPath $interceptionPath -PathType Leaf) -and
        (Get-Sha256 $interceptionPath) -eq $interceptionDllSha256.ToLowerInvariant()) {
        Write-Host "Using cached Interception 1.0.1 x64 DLL."
        return
    }

    $downloadPath = Join-Path $cacheRoot "interception-1.0.1.download.zip"
    $extractPath = Join-Path $cacheRoot "interception-1.0.1.extract"
    $temporaryDLL = $interceptionPath + ".tmp"

    try {
        Write-Host "Downloading the official Interception 1.0.1 release..."
        Invoke-WebRequest -Uri $interceptionArchiveUrl -OutFile $downloadPath -UseBasicParsing
        if ((Get-Sha256 $downloadPath) -ne $interceptionArchiveSha256.ToLowerInvariant()) {
            throw "The downloaded Interception release archive failed SHA-256 verification."
        }

        if (Test-Path -LiteralPath $extractPath) {
            Remove-Item -LiteralPath $extractPath -Recurse -Force
        }
        New-Item -ItemType Directory -Force -Path $extractPath | Out-Null
        Add-Type -AssemblyName System.IO.Compression.FileSystem
        [System.IO.Compression.ZipFile]::ExtractToDirectory($downloadPath, $extractPath)

        $dllCandidates = @(
            Get-ChildItem -LiteralPath $extractPath -Filter "interception.dll" -File -Recurse |
                Where-Object { $_.Directory.Name -in @("x64", "amd64") }
        )
        if ($dllCandidates.Count -ne 1) {
            throw "Expected exactly one x64 Interception DLL in the official release; found $($dllCandidates.Count)."
        }
        if ((Get-Sha256 $dllCandidates[0].FullName) -ne $interceptionDllSha256.ToLowerInvariant()) {
            throw "The extracted Interception DLL failed SHA-256 verification."
        }

        Copy-Item -LiteralPath $dllCandidates[0].FullName -Destination $temporaryDLL -Force
        Move-Item -LiteralPath $temporaryDLL -Destination $interceptionPath -Force
        Write-Host "Cached verified Interception DLL."
    }
    finally {
        Remove-Item -LiteralPath $downloadPath -Force -ErrorAction SilentlyContinue
        Remove-Item -LiteralPath $extractPath -Recurse -Force -ErrorAction SilentlyContinue
        Remove-Item -LiteralPath $temporaryDLL -Force -ErrorAction SilentlyContinue
    }
}

function Ensure-WhisperRuntime {
    if ((Test-Path -LiteralPath $whisperArchivePath -PathType Leaf) -and
        (Get-Sha256 $whisperArchivePath) -eq $whisperArchiveSha256.ToLowerInvariant()) {
        Write-Host "Using cached prebuilt $whisperRuntimeVersion runtime."
        return
    }

    $downloadPath = $whisperArchivePath + ".download"
    try {
        Write-Host "Downloading prebuilt whisper.cpp 1.9.6 Windows x64 Vulkan runtime..."
        Invoke-WebRequest -Uri $whisperArchiveUrl -OutFile $downloadPath -UseBasicParsing
        if ((Get-Sha256 $downloadPath) -ne $whisperArchiveSha256.ToLowerInvariant()) {
            throw "The downloaded Whisper runtime failed SHA-256 verification."
        }
        Move-Item -LiteralPath $downloadPath -Destination $whisperArchivePath -Force
        Write-Host "Cached verified prebuilt whisper.cpp runtime."
    }
    finally {
        Remove-Item -LiteralPath $downloadPath -Force -ErrorAction SilentlyContinue
    }
}

New-Item -ItemType Directory -Force -Path $cacheRoot | Out-Null
Ensure-InterceptionDLL
Ensure-WhisperRuntime

if (-not (Test-Path -LiteralPath $interceptionPath -PathType Leaf) -or
    -not (Test-Path -LiteralPath $whisperArchivePath -PathType Leaf)) {
    throw "Native runtime preparation did not produce all required embedded assets."
}

Write-Host "Native runtime cache is ready."
