param(
    [Parameter(Mandatory = $true)]
    [string] $Command
)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version Latest

if ($env:OS -ne "Windows_NT") {
    throw "The Interception CGo build requires Windows."
}

$vswhere = Join-Path ${env:ProgramFiles(x86)} "Microsoft Visual Studio\Installer\vswhere.exe"
if (-not (Test-Path -LiteralPath $vswhere -PathType Leaf)) {
    throw "Visual Studio Installer was not found. Install Visual Studio C++ Build Tools with the C++ Clang tools and Windows SDK."
}

$vsPath = & $vswhere -latest -products "*" -requires Microsoft.VisualStudio.Component.VC.Llvm.Clang -property installationPath
if ($LASTEXITCODE -ne 0 -or [string]::IsNullOrWhiteSpace($vsPath)) {
    throw "Visual Studio C++ Clang tools were not found. Install Microsoft.VisualStudio.Component.VC.Llvm.Clang."
}

$vcvars = Join-Path $vsPath "VC\Auxiliary\Build\vcvars64.bat"
$clangDir = Join-Path $vsPath "VC\Tools\Llvm\x64\bin"
foreach ($path in @(
    (Join-Path $clangDir "clang.exe"),
    (Join-Path $clangDir "lld-link.exe"),
    $vcvars
)) {
    if (-not (Test-Path -LiteralPath $path -PathType Leaf)) {
        throw "Required MSVC/Clang build tool is missing: $path"
    }
}

$environment = & $env:ComSpec /d /c ('call "' + $vcvars + '" >nul && set')
if ($LASTEXITCODE -ne 0) {
    throw "Visual Studio x64 C++ environment setup failed: $LASTEXITCODE"
}
foreach ($line in $environment) {
    if ($line -match '^([^=]+)=(.*)$') {
        [Environment]::SetEnvironmentVariable($Matches[1], $Matches[2], "Process")
    }
}

$env:PATH = "$clangDir;$env:PATH"
$target = (& clang.exe -dumpmachine | Out-String).Trim()
if ($LASTEXITCODE -ne 0 -or $target -notmatch '^x86_64.*windows.*msvc$') {
    throw "Clang must target Windows x64 MSVC; detected: $target"
}

$env:CC = "clang"
$env:CGO_ENABLED = "1"
# Wails dev invokes go run without its own external-linker flags.
$env:GOFLAGS = "-ldflags=-extldflags=-fuse-ld=lld"

Write-Host "CGo enabled with $(& clang.exe --version | Select-Object -First 1)"
$scriptBlock = [ScriptBlock]::Create($Command)
& $scriptBlock
$exitCode = $LASTEXITCODE
if ($null -ne $exitCode -and $exitCode -ne 0) {
    exit $exitCode
}
