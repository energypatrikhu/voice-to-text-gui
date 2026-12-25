param(
    [Parameter(Mandatory = $true)]
    [ValidateSet("major", "minor", "patch")]
    [string]$Bump,

    [string]$Notes
)

$ErrorActionPreference = "Stop"

$branch = (git branch --show-current).Trim()
if ([string]::IsNullOrWhiteSpace($branch)) {
    throw "A named branch must be checked out before creating a release."
}

if (-not [string]::IsNullOrWhiteSpace((git status --porcelain))) {
    throw "Commit or stash all working-tree changes before creating a release."
}

git fetch origin --tags
if ($LASTEXITCODE -ne 0) {
    throw "Could not fetch the latest tags from origin."
}

$latest = $null
foreach ($tag in (git tag --list "v*" --sort=-v:refname)) {
    if ($tag -match '^v?(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$') {
        $latest = @{
            Major = [int]$Matches[1]
            Minor = [int]$Matches[2]
            Patch = [int]$Matches[3]
        }
        break
    }
}

if ($null -eq $latest) {
    $latest = @{ Major = 0; Minor = 0; Patch = 0 }
}

switch ($Bump) {
    "major" { $latest.Major++; $latest.Minor = 0; $latest.Patch = 0 }
    "minor" { $latest.Minor++; $latest.Patch = 0 }
    "patch" { $latest.Patch++ }
}

$version = "$($latest.Major).$($latest.Minor).$($latest.Patch)"
$tagName = "v$version"
if (git tag --list $tagName) {
    throw "Tag $tagName already exists."
}

if ([string]::IsNullOrWhiteSpace($Notes)) {
    Write-Host "Enter the release description (Markdown is supported)."
    Write-Host "Add bullet points or paragraphs; submit an empty line to finish."
    $noteLines = [System.Collections.Generic.List[string]]::new()
    while ($true) {
        $line = Read-Host
        if ([string]::IsNullOrWhiteSpace($line)) {
            break
        }
        $noteLines.Add($line)
    }
    $Notes = $noteLines -join [Environment]::NewLine
}

if ([string]::IsNullOrWhiteSpace($Notes)) {
    throw "A non-empty release description is required. No branch or tag was pushed."
}

$notesPath = [System.IO.Path]::GetTempFileName()
try {
    [System.IO.File]::WriteAllText(
        $notesPath,
        $Notes.Trim() + [Environment]::NewLine,
        [System.Text.UTF8Encoding]::new($false)
    )

    git push origin HEAD
    if ($LASTEXITCODE -ne 0) {
        throw "Could not push the current branch."
    }

    git tag -a $tagName -F $notesPath
    if ($LASTEXITCODE -ne 0) {
        throw "Could not create tag $tagName."
    }

    git push origin $tagName
    if ($LASTEXITCODE -ne 0) {
        throw "Could not push tag $tagName."
    }
}
finally {
    Remove-Item -LiteralPath $notesPath -Force -ErrorAction SilentlyContinue
}

Write-Host "Pushed $tagName with release notes. GitHub Actions will build and publish the portable update."
