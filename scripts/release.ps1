param(
    [Parameter(Mandatory = $true)]
    [ValidateSet("major", "minor", "patch")]
    [string]$Bump
)

$ErrorActionPreference = "Stop"

$branch = (git branch --show-current).Trim()
if ([string]::IsNullOrWhiteSpace($branch)) {
    throw "A named branch must be checked out before creating a release."
}

if (-not [string]::IsNullOrWhiteSpace((git status --porcelain))) {
    throw "Commit or stash all working-tree changes before creating a release."
}

# Fetch remote tags into a separate namespace. This avoids overwriting or
# rejecting local tags that point to a different commit than their remote
# counterparts (for example, after a tag was recreated on GitHub).
git fetch origin "+refs/tags/*:refs/remotes/origin/tags/*"
if ($LASTEXITCODE -ne 0) {
    throw "Could not fetch the latest tags from origin."
}

$latest = $null
$previousTag = $null
$remoteTags = @(git for-each-ref --sort=-version:refname --format="%(refname:strip=4)" refs/remotes/origin/tags)
if ($LASTEXITCODE -ne 0) {
    throw "Could not read the fetched tags from origin."
}

foreach ($tag in $remoteTags) {
    if ($tag -match '^v?(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)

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
if (git show-ref --verify --quiet "refs/tags/$tagName") {
    throw "Local tag $tagName already exists. Inspect it before creating this release."
}
if (git show-ref --verify --quiet "refs/remotes/origin/tags/$tagName") {
    throw "Remote tag $tagName already exists. Refresh the release version before continuing."
}

if ($null -ne $previousTag) {
    $range = "$previousTag..HEAD"
    $heading = "## Changes since $previousTag"
}
else {
    $range = "HEAD"
    $heading = "## Changes"
}

$changes = @(git log --no-merges --no-decorate --format="- %s (%h)" $range)
if ($LASTEXITCODE -ne 0) {
    throw "Could not generate the change list from Git history."
}

$changes = @($changes | Where-Object { -not [string]::IsNullOrWhiteSpace($_) })
if ($changes.Count -eq 0) {
    throw "There are no commits since the previous release. No release was created."
}

$notes = @(
    $heading
    ""
    $changes
) -join [Environment]::NewLine

Write-Host ""
Write-Host "Release: $tagName"
Write-Host "Generated release description:"
Write-Host $notes
Write-Host ""

$notesPath = [System.IO.Path]::GetTempFileName()
try {
    [System.IO.File]::WriteAllText(
        $notesPath,
        $notes + [Environment]::NewLine,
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

Write-Host "Pushed $tagName with automatically generated release notes. GitHub Actions will build and publish the portable update."
) {
        $latest = @{
            Major = [int]$Matches[1]
            Minor = [int]$Matches[2]
            Patch = [int]$Matches[3]
        }
        $previousTag = "refs/remotes/origin/tags/$tag"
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

if ($null -ne $previousTag) {
    $range = "$previousTag..HEAD"
    $heading = "## Changes since $previousTag"
}
else {
    $range = "HEAD"
    $heading = "## Changes"
}

$changes = @(git log --no-merges --no-decorate --format="- %s (%h)" $range)
if ($LASTEXITCODE -ne 0) {
    throw "Could not generate the change list from Git history."
}

$changes = @($changes | Where-Object { -not [string]::IsNullOrWhiteSpace($_) })
if ($changes.Count -eq 0) {
    throw "There are no commits since the previous release. No release was created."
}

$notes = @(
    $heading
    ""
    $changes
) -join [Environment]::NewLine

Write-Host ""
Write-Host "Release: $tagName"
Write-Host "Generated release description:"
Write-Host $notes
Write-Host ""

$notesPath = [System.IO.Path]::GetTempFileName()
try {
    [System.IO.File]::WriteAllText(
        $notesPath,
        $notes + [Environment]::NewLine,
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

Write-Host "Pushed $tagName with automatically generated release notes. GitHub Actions will build and publish the portable update."
