$ErrorActionPreference = "Stop"
Set-StrictMode -Version Latest

$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$cacheRoot = Join-Path $repoRoot "backend/cache/native/windows/amd64"
$interceptionPath = Join-Path $cacheRoot "interception.dll"
$whisperArchivePath = Join-Path $cacheRoot "whisper-runtime.zip"
$whisperMetadataPath = Join-Path $cacheRoot "whisper-runtime.json"

$interceptionArchiveUrl = "https://github.com/oblitum/Interception/releases/download/v1.0.1/Interception.zip"
$interceptionArchiveSha256 = "AD038963D6413055765128B0B931F6E765147C9916DBA79E65D872B261F9AF10"
$interceptionDllSha256 = "AB88164C11B1B48488772D4C3BFAA4509D5B0AE9DBC5A691DC4F96F0260443C8"

$whisperAssetsPath = Join-Path $repoRoot "backend/whisper_assets_windows.go"
$whisperAssetsSource = Get-Content -LiteralPath $whisperAssetsPath -Raw
$versionMatch = [regex]::Match($whisperAssetsSource, 'whisperRuntimeVersion\s*=\s*"([^"]+)"')
if (-not $versionMatch.Success) {
    throw "Could not read whisperRuntimeVersion from backend/whisper_assets_windows.go."
}
$whisperRuntimeVersion = $versionMatch.Groups[1].Value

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
        if (Test-Path -LiteralPath $extractPath) {
            Remove-Item -LiteralPath $extractPath -Recurse -Force
        }
        New-Item -ItemType Directory -Force -Path $extractPath | Out-Null

        # Use the two-argument .NET Framework overload supported by both
        # Windows PowerShell 5.1 and PowerShell 7.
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

function Initialize-MSVCEnvironment {
    if ($env:VSCMD_VER -and (Get-Command cl.exe -ErrorAction SilentlyContinue)) {
        return
    }

    $programFilesX86 = [Environment]::GetFolderPath("ProgramFilesX86")
    $vsWhere = Join-Path $programFilesX86 "Microsoft Visual Studio/Installer/vswhere.exe"
    if (-not (Test-Path -LiteralPath $vsWhere -PathType Leaf)) {
        if (Get-Command cl.exe -ErrorAction SilentlyContinue) {
            return
        }
        throw "Visual Studio 2022 C++ Build Tools (MSVC x64) are required to build the Whisper runtime."
    }

    $installPath = & $vsWhere -latest -products "*" -requires Microsoft.VisualStudio.Component.VC.Tools.x86.x64 -property installationPath |
        Select-Object -First 1
    if (-not $installPath) {
        throw "Could not locate Visual Studio C++ Build Tools with vswhere."
    }

    $devCommand = Join-Path $installPath "Common7/Tools/VsDevCmd.bat"
    if (-not (Test-Path -LiteralPath $devCommand -PathType Leaf)) {
        throw "Visual Studio developer environment script was not found: $devCommand"
    }

    # Run VsDevCmd in a child cmd.exe and import its resulting environment.
    # A temporary batch file keeps cmd.exe syntax out of the PowerShell parser,
    # including Windows PowerShell 5.1 used by the local Task runner.
    $environmentBatchPath = Join-Path $cacheRoot "initialize-msvc-environment.cmd"
    $batchContent = @"
@echo off
call "$devCommand" -arch=x64 -host_arch=x64 >nul
if errorlevel 1 exit /b 1
set
"@

    Set-Content -LiteralPath $environmentBatchPath -Value $batchContent -Encoding ASCII
    try {
        $commandLine = 'call "{0}"' -f $environmentBatchPath
        $environmentLines = & $env:ComSpec /d /s /c $commandLine
        $commandExitCode = $LASTEXITCODE
        if ($commandExitCode -ne 0) {
            throw "Could not initialize the Visual Studio x64 compiler environment (cmd.exe exit code $commandExitCode)."
        }

        foreach ($line in $environmentLines) {
            $separator = $line.IndexOf("=")
            if ($separator -le 0) {
                continue
            }

            $name = $line.Substring(0, $separator)
            if ($name.StartsWith("=")) {
                continue
            }

            Set-Item -Path ("Env:" + $name) -Value $line.Substring($separator + 1)
        }
    }
    finally {
        Remove-Item -LiteralPath $environmentBatchPath -Force -ErrorAction SilentlyContinue
    }

    if (-not (Get-Command cl.exe -ErrorAction SilentlyContinue)) {
        throw "The Visual Studio environment did not expose cl.exe."
    }
}

function Get-WhisperFingerprint {
    $inputs = @(
        (Join-Path $repoRoot "native/whisper/CMakeLists.txt"),
        (Join-Path $repoRoot "native/whisper/voice_whisper.cpp"),
        $PSCommandPath,
        (Join-Path $repoRoot "backend/whisper_assets_windows.go")
    )
    $parts = @($whisperRuntimeVersion)
    foreach ($inputPath in $inputs) {
        $parts += (Get-Sha256 $inputPath)
    }

    $bytes = [System.Text.Encoding]::UTF8.GetBytes(($parts -join [Environment]::NewLine))
    $sha = [System.Security.Cryptography.SHA256]::Create()
    try {
        return [BitConverter]::ToString($sha.ComputeHash($bytes)).Replace("-", "").ToLowerInvariant()
    }
    finally {
        $sha.Dispose()
    }
}

function Test-CachedWhisperRuntime([string] $Fingerprint) {
    if (-not (Test-Path -LiteralPath $whisperArchivePath -PathType Leaf) -or
        -not (Test-Path -LiteralPath $whisperMetadataPath -PathType Leaf)) {
        return $false
    }

    try {
        $metadata = Get-Content -LiteralPath $whisperMetadataPath -Raw | ConvertFrom-Json
        return $metadata.version -eq $whisperRuntimeVersion -and
            $metadata.fingerprint -eq $Fingerprint -and
            $metadata.sha256 -eq (Get-Sha256 $whisperArchivePath)
    }
    catch {
        return $false
    }
}

function Build-WhisperRuntime([string] $Fingerprint) {
    Initialize-MSVCEnvironment

    foreach ($tool in @("cmake.exe", "ninja.exe", "git.exe")) {
        if (-not (Get-Command $tool -ErrorAction SilentlyContinue)) {
            throw "Required native build tool '$tool' was not found in PATH after initializing Visual Studio."
        }
    }
    if ([string]::IsNullOrWhiteSpace($env:VULKAN_SDK) -or
        -not (Test-Path -LiteralPath (Join-Path $env:VULKAN_SDK "Include/vulkan/vulkan.h") -PathType Leaf)) {
        throw "The Vulkan SDK is required to build the native runtime. Install the Vulkan SDK and set VULKAN_SDK."
    }

    $buildPath = Join-Path $repoRoot "build/native-whisper"
    $packagePath = Join-Path $cacheRoot "whisper-package"
    $temporaryArchive = $whisperArchivePath + ".tmp"

    if (Test-Path -LiteralPath $packagePath) {
        Remove-Item -LiteralPath $packagePath -Recurse -Force
    }
    New-Item -ItemType Directory -Force -Path $packagePath | Out-Null

    Push-Location $repoRoot
    try {
        Write-Host "Configuring pinned whisper.cpp with the Vulkan backend..."
        & cmake -S "native/whisper" -B "build/native-whisper" -G Ninja -DCMAKE_BUILD_TYPE=Release -DCMAKE_C_COMPILER=cl -DCMAKE_CXX_COMPILER=cl
        if ($LASTEXITCODE -ne 0) {
            throw "whisper.cpp CMake configuration failed."
        }

        Write-Host "Building voice-whisper and its native runtime dependencies..."
        & cmake --build "build/native-whisper" --config Release --parallel 4 --target voice-whisper
        if ($LASTEXITCODE -ne 0) {
            throw "whisper.cpp Vulkan build failed."
        }

        $dllFiles = @(Get-ChildItem -LiteralPath $buildPath -Filter "*.dll" -File -Recurse)
        if ($dllFiles.Count -eq 0) {
            throw "The native build did not produce any DLLs."
        }

        $names = @{}
        foreach ($dll in $dllFiles) {
            if ($names.ContainsKey($dll.Name)) {
                throw "Duplicate runtime DLL name: $($dll.Name)"
            }
            $names[$dll.Name] = $true
            Copy-Item -LiteralPath $dll.FullName -Destination (Join-Path $packagePath $dll.Name)
        }

        $required = @("voice-whisper.dll", "whisper.dll", "ggml.dll", "ggml-base.dll", "ggml-vulkan.dll")
        foreach ($name in $required) {
            if (-not (Test-Path -LiteralPath (Join-Path $packagePath $name) -PathType Leaf)) {
                throw "Required Whisper runtime DLL is missing: $name"
            }
        }
        if (-not (Get-ChildItem -LiteralPath $packagePath -Filter "ggml-cpu-*.dll" -File)) {
            throw "No runtime-dispatched GGML CPU backend DLLs were produced."
        }

        if (Test-Path -LiteralPath $temporaryArchive) {
            Remove-Item -LiteralPath $temporaryArchive -Force
        }
        Compress-Archive -Path (Join-Path $packagePath "*") -DestinationPath $temporaryArchive -CompressionLevel Optimal
        Move-Item -LiteralPath $temporaryArchive -Destination $whisperArchivePath -Force

        $archiveHash = Get-Sha256 $whisperArchivePath
        $metadata = @{
            version = $whisperRuntimeVersion
            fingerprint = $Fingerprint
            sha256 = $archiveHash
        } | ConvertTo-Json
        Set-Content -LiteralPath $whisperMetadataPath -Value $metadata -Encoding UTF8

        Write-Host "Cached Whisper runtime archive ($((Get-Item -LiteralPath $whisperArchivePath).Length) bytes)."
    }
    finally {
        Pop-Location
        Remove-Item -LiteralPath $packagePath -Recurse -Force -ErrorAction SilentlyContinue
        Remove-Item -LiteralPath $temporaryArchive -Force -ErrorAction SilentlyContinue
    }
}

New-Item -ItemType Directory -Force -Path $cacheRoot | Out-Null
Ensure-InterceptionDLL

$fingerprint = Get-WhisperFingerprint
if (Test-CachedWhisperRuntime $fingerprint) {
    Write-Host "Using cached whisper.cpp Vulkan runtime."
}
else {
    Build-WhisperRuntime $fingerprint
}

if (-not (Test-Path -LiteralPath $interceptionPath -PathType Leaf) -or
    -not (Test-Path -LiteralPath $whisperArchivePath -PathType Leaf)) {
    throw "Native runtime preparation did not produce all required embedded assets."
}

Write-Host "Native runtime cache is ready."
