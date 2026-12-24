$ErrorActionPreference = "Stop"
$repoRoot = Split-Path -Parent $PSScriptRoot
Set-Location $repoRoot

function Invoke-NativeStep {
    param(
        [Parameter(Mandatory = $true)][string]$Name,
        [Parameter(Mandatory = $true)][scriptblock]$Command
    )

    Write-Host ""
    Write-Host "==> $Name" -ForegroundColor Cyan
    & $Command
    $code = $LASTEXITCODE
    if ($code -ne 0) {
        throw "$Name failed with exit code $code."
    }
}

$submodulePath = Join-Path $repoRoot "backend/parakeet"
$project = Join-Path $repoRoot "backend/parakeet-worker/Parakeet.Worker.csproj"
$publishDir = Join-Path $repoRoot "backend/resources/native/windows/amd64/parakeet-worker"
$publishedExe = Join-Path $publishDir "Parakeet.Worker.exe"
$embeddedExe = Join-Path $repoRoot "backend/resources/native/windows/amd64/Parakeet.Worker.exe"

if (-not (Get-Command git -ErrorAction SilentlyContinue)) {
    throw "Git is required but was not found on PATH."
}
if (-not (Get-Command dotnet -ErrorAction SilentlyContinue)) {
    throw ".NET 10 SDK is required. Install the .NET 10 SDK and reopen PowerShell."
}
if (-not (Test-Path $project)) {
    throw "Worker project not found: $project"
}

$sdkList = & dotnet --list-sdks
if ($LASTEXITCODE -ne 0) {
    throw "Unable to query installed .NET SDKs."
}
if (-not ($sdkList | Where-Object { $_ -match '^10\.' })) {
    throw ".NET 10 SDK is not installed. Installed SDKs: $($sdkList -join ', '). Install the .NET 10 SDK and retry."
}

Invoke-NativeStep "Initialize ParakeetSharp Git submodule" {
    git submodule update --init --recursive
}
if (-not (Test-Path (Join-Path $submodulePath "src/Parakeet/Parakeet.csproj"))) {
    throw "ParakeetSharp submodule is incomplete at $submodulePath. Check Git/network access and retry 'git submodule update --init --recursive'."
}

New-Item -ItemType Directory -Force $publishDir | Out-Null
Invoke-NativeStep "Publish self-contained Parakeet worker (.NET 10, win-x64)" {
    dotnet publish $project -c Release -r win-x64 --self-contained true -p:PublishSingleFile=true -p:IncludeNativeLibrariesForSelfExtract=true -o $publishDir
}

if (-not (Test-Path $publishedExe)) {
    throw "dotnet publish returned success but did not produce $publishedExe"
}
$file = Get-Item $publishedExe
if ($file.Length -lt 1MB) {
    throw "Published worker is unexpectedly small ($($file.Length) bytes). Refusing to replace the Go embed file."
}

Copy-Item -LiteralPath $publishedExe -Destination $embeddedExe -Force
Write-Host ""
Write-Host "Parakeet worker staged for Go embedding: $embeddedExe ($([math]::Round($file.Length / 1MB, 1)) MiB)" -ForegroundColor Green
