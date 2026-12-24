param(
    [string]$Destination = "build/native"
)

$ErrorActionPreference = "Stop"

# Pinned to the node-interception source revision that shipped the x64 DLL
# used by the original @energypatrikhu/node-hardware dependency.
$revision = "181a6f21316119d79e5eee4db7739c4d3d41a0e7"
$url = "https://raw.githubusercontent.com/Rami-Sabbagh/node-interception/$revision/interception/x64/interception.dll"

$destinationPath = [System.IO.Path]::GetFullPath($Destination)
New-Item -ItemType Directory -Force -Path $destinationPath | Out-Null
$outputPath = Join-Path $destinationPath "interception.dll"

Write-Host "Downloading the x64 Interception runtime..."
Invoke-WebRequest -Uri $url -OutFile $outputPath -UseBasicParsing

$file = Get-Item -LiteralPath $outputPath
if ($file.Length -ne 11264) {
    Remove-Item -LiteralPath $outputPath -Force -ErrorAction SilentlyContinue
    throw "Unexpected interception.dll size ($($file.Length) bytes); expected 11264 bytes."
}

Write-Host "Interception runtime installed at $outputPath"
