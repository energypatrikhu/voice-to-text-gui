param(
    [string]$Output = "bin/voice-to-text.exe"
)

$ErrorActionPreference = "Stop"

$version = "dev"
if ($env:GITHUB_REF -match '^refs/tags/v(.+)$') {
    $version = $Matches[1]
}
else {
    # "git describe --exact-match" exits with an error when HEAD is not tagged.
    # Enumerating tags pointing at HEAD avoids that expected-error path in Windows PowerShell 5.1.
    $tags = @(git tag --points-at HEAD)
    if ($LASTEXITCODE -ne 0) {
        throw "Could not read Git tags for the current commit."
    }

    foreach ($tag in $tags) {
        if ($tag -match '^v(.+)$') {
            $version = $Matches[1]
            break
        }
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
