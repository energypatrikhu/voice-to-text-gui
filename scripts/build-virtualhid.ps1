$ErrorActionPreference = "Stop"
Set-StrictMode -Version Latest

$repositoryRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$cmakeVersion = "4.5.2"
$minimumCMakeVersion = [version]"3.24.0"
$archiveName = "cmake-$cmakeVersion-windows-x86_64.zip"
$archiveUrl = "https://github.com/Kitware/CMake/releases/download/v$cmakeVersion/$archiveName"
$archiveSha256 = "146cb18047db605762c0ac1297fc52236d6d03ac0b866a40bbd680534d96d01d"

function Get-Sha256Hex {
    param([Parameter(Mandatory = $true)][string]$Path)

    $algorithm = [System.Security.Cryptography.SHA256]::Create()
    $stream = [System.IO.File]::OpenRead($Path)
    try {
        $hash = $algorithm.ComputeHash($stream)
        return [System.BitConverter]::ToString($hash).Replace("-", "").ToLowerInvariant()
    }
    finally {
        $stream.Dispose()
        $algorithm.Dispose()
    }
}

function Test-CMakeVersion {
    param([Parameter(Mandatory = $true)][string]$Executable)

    if (-not (Test-Path -LiteralPath $Executable -PathType Leaf)) {
        return $false
    }

    try {
        $startInfo = New-Object System.Diagnostics.ProcessStartInfo
        $startInfo.FileName = $Executable
        $startInfo.Arguments = "--version"
        $startInfo.UseShellExecute = $false
        $startInfo.CreateNoWindow = $true
        $startInfo.RedirectStandardOutput = $true
        $startInfo.RedirectStandardError = $true

        $process = New-Object System.Diagnostics.Process
        $process.StartInfo = $startInfo
        if (-not $process.Start()) {
            return $false
        }

        $versionOutput = $process.StandardOutput.ReadToEnd()
        $process.WaitForExit()
        if ($process.ExitCode -ne 0) {
            return $false
        }
        $versionLine = ($versionOutput -split "\r?\n" | Select-Object -First 1)
    }
    catch {
        return $false
    }
    finally {
        if ($null -ne $process) {
            $process.Dispose()
        }
    }

    $match = [regex]::Match([string]$versionLine, "^cmake version (?<version>\d+\.\d+(?:\.\d+)?)")
    if (-not $match.Success) {
        return $false
    }

    return ([version]$match.Groups["version"].Value) -ge $minimumCMakeVersion
}

function Find-CMake {
    $command = Get-Command cmake -ErrorAction SilentlyContinue
    if ($null -ne $command -and $command.CommandType -eq "Application") {
        if (Test-CMakeVersion -Executable $command.Source) {
            return $command.Source
        }
    }

    # Visual Studio can ship CMake without adding it to PATH.
    $programFilesX86 = [Environment]::GetFolderPath("ProgramFilesX86")
    $vswhere = Join-Path $programFilesX86 "Microsoft Visual Studio\Installer\vswhere.exe"
    if (Test-Path -LiteralPath $vswhere -PathType Leaf) {
        $installations = @(& $vswhere -all -property installationPath 2>$null)
        foreach ($installation in $installations) {
            if ([string]::IsNullOrWhiteSpace($installation)) {
                continue
            }

            $candidate = Join-Path $installation "Common7\IDE\CommonExtensions\Microsoft\CMake\CMake\bin\cmake.exe"
            if (Test-CMakeVersion -Executable $candidate) {
                return $candidate
            }
        }
    }

    return $null
}

$cmakeExecutable = Find-CMake
if ($null -eq $cmakeExecutable) {
    $toolsDirectory = Join-Path $repositoryRoot "build\tools"
    $portableDirectory = Join-Path $toolsDirectory "cmake-$cmakeVersion"
    $portableExecutable = Join-Path $portableDirectory "cmake-$cmakeVersion-windows-x86_64\bin\cmake.exe"
    $archivePath = Join-Path $toolsDirectory $archiveName

    New-Item -ItemType Directory -Force -Path $toolsDirectory | Out-Null

    if (Test-Path -LiteralPath $archivePath -PathType Leaf) {
        $existingHash = Get-Sha256Hex -Path $archivePath
        if ($existingHash -ne $archiveSha256) {
            Remove-Item -LiteralPath $archivePath -Force
        }
    }

    if (-not (Test-Path -LiteralPath $archivePath -PathType Leaf)) {
        Write-Host "Downloading portable CMake $cmakeVersion..."
        try {
            Invoke-WebRequest -Uri $archiveUrl -OutFile $archivePath -UseBasicParsing
        }
        catch {
            Remove-Item -LiteralPath $archivePath -Force -ErrorAction SilentlyContinue
            throw "Could not download CMake $cmakeVersion from $archiveUrl. $($_.Exception.Message)"
        }
    }

    $downloadedHash = Get-Sha256Hex -Path $archivePath
    if ($downloadedHash -ne $archiveSha256) {
        Remove-Item -LiteralPath $archivePath -Force
        throw "CMake archive SHA-256 mismatch. Expected $archiveSha256, received $downloadedHash."
    }

    if (-not (Test-Path -LiteralPath $portableExecutable -PathType Leaf)) {
        if (Test-Path -LiteralPath $portableDirectory) {
            Remove-Item -LiteralPath $portableDirectory -Recurse -Force
        }

        New-Item -ItemType Directory -Force -Path $portableDirectory | Out-Null
        Write-Host "Extracting portable CMake $cmakeVersion..."
        Add-Type -AssemblyName System.IO.Compression.FileSystem
        [System.IO.Compression.ZipFile]::ExtractToDirectory($archivePath, $portableDirectory)
    }

    if (-not (Test-CMakeVersion -Executable $portableExecutable)) {
        throw "The portable CMake executable was not found or is not usable: $portableExecutable"
    }

    $cmakeExecutable = $portableExecutable
}

Write-Host "Using CMake: $cmakeExecutable"
& $cmakeExecutable --version
if ($LASTEXITCODE -ne 0) {
    throw "Could not execute CMake."
}

Push-Location $repositoryRoot
try {
    & $cmakeExecutable -S "native/virtualhid" -B "build/native-virtualhid" -A x64
    if ($LASTEXITCODE -ne 0) {
        throw "libvirtualhid bridge CMake configuration failed (exit code $LASTEXITCODE). Ensure the Visual Studio C++ build tools are installed."
    }

    & $cmakeExecutable --build "build/native-virtualhid" --config Release --target voice-virtualhid-bridge --parallel 4
    if ($LASTEXITCODE -ne 0) {
        throw "libvirtualhid bridge build failed (exit code $LASTEXITCODE)."
    }

    $bridgePath = "backend/resources/native/windows/amd64/libvirtualhid-bridge.dll"
    if (-not (Test-Path -LiteralPath $bridgePath -PathType Leaf)) {
        throw "The libvirtualhid bridge build completed without producing $bridgePath."
    }

    Write-Host "libvirtualhid bridge ready: $bridgePath"
}
finally {
    Pop-Location
}
