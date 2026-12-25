param(
    [string]$Output = "bin/voice-to-text.exe"
)

$ErrorActionPreference = "Stop"

$version = "dev"
if ($env:GITHUB_REF -match '^refs/tags/v(.+)$') {
    $version = $Matches[1]
}
else {
    $tag = git describe --tags --exact-match HEAD 2>$null
    if ($LASTEXITCODE -eq 0 -and $tag -match '^v(.+)$') {
        $version = $Matches[1]
    }
}

if ($version -ne "dev" -and $version -notmatch '^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$') {
    throw "Invalid semantic version: $version"
}

$outputDirectory = Split-Path -Parent $Output
if ($outputDirectory) {
    New-Item -ItemType Directory -Force -Path $outputDirectory | Out-Null
}

$ldflags = "-w -s -H windowsgui -X main.appVersion=$version"
go build -tags production -trimpath -buildvcs=false "-ldflags=$ldflags" -o $Output ./backend
if ($LASTEXITCODE -ne 0) {
    throw "Windows application build failed."
}
Write-Host "Built $Output (version: $version)"
