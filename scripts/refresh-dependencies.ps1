$ErrorActionPreference = "Stop"
Set-StrictMode -Version Latest

$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$frontendRoot = Join-Path $repoRoot "frontend"
$utf8NoBom = New-Object System.Text.UTF8Encoding -ArgumentList $false

function Invoke-Checked {
    param(
        [Parameter(Mandatory = $true)][string] $FilePath,
        [Parameter(Mandatory = $true)][string[]] $ArgumentList
    )

    Write-Host ([Environment]::NewLine + "> $FilePath $($ArgumentList -join ' ')") -ForegroundColor Cyan
    & $FilePath @ArgumentList
    if ($LASTEXITCODE -ne 0) {
        throw "Command failed with exit code $LASTEXITCODE : $FilePath $($ArgumentList -join ' ')"
    }
}

function Write-Utf8File {
    param([string] $Path, [string] $Content)
    [System.IO.File]::WriteAllText($Path, $Content, $utf8NoBom)
}

Push-Location $repoRoot
try {
    # Update every module used by the Go packages, then normalize the module graph.
    # The workflow gates all generated lockfiles on backend and native Go tests.
    Invoke-Checked "go" @("get", "-u", "./...")
    Invoke-Checked "go" @("mod", "tidy")

    $wailsVersion = (& go list -m -f '{{.Version}}' github.com/wailsapp/wails/v3 | Out-String).Trim()
    if ($LASTEXITCODE -ne 0 -or [string]::IsNullOrWhiteSpace($wailsVersion)) {
        throw "Could not resolve the selected Wails framework module version."
    }
    $wailsRuntimeVersion = $wailsVersion -replace '^[vV]', ''

    Push-Location $frontendRoot
    try {
        # The Tailwind 3-to-4 upgrader must run while the old dependency graph is installed.
        Invoke-Checked "bun" @("install", "--frozen-lockfile")
        Invoke-Checked "npx" @("--yes", "@tailwindcss/upgrade", "--force")

        # Refresh all declared frontend dependencies, including major versions.
        Invoke-Checked "bun" @("install")
        Invoke-Checked "bun" @("update", "--latest")
        Invoke-Checked "bun" @("add", "--dev", "--exact", "@tailwindcss/vite@latest")
        Invoke-Checked "bun" @("add", "--dev", "--exact", "@sveltejs/ts-content-mapper@latest")

        # SvelteKit 3 migration (config relocation, API migrations and automated source fixes).
        Invoke-Checked "npx" @("--yes", "sv", "migrate", "sveltekit-3", "--tasks", "all", "--confirm", "--no-git-check")

        # Migrate removed $app/stores usages to the Svelte 5 $app/state API.
        Invoke-Checked "npx" @("--yes", "sv", "migrate", "app-state", "--confirm", "--no-git-check")

        # SvelteKit 3 generates a review file for potentially relevant migrations.
        # The app-state task is handled above. The remaining page.url finding is
        # read-only in this app, and dev assets are loaded from the same Vite origin.
        $appSourceRoot = Join-Path $frontendRoot "src"
        $svelteFiles = @(Get-ChildItem -LiteralPath $appSourceRoot -Recurse -File |
            Where-Object { $_.Extension -eq ".svelte" })
        $unresolvedSvelteTasks = @(
            foreach ($file in $svelteFiles) {
                Select-String -LiteralPath $file.FullName -Pattern '["'']\$app/stores["'']|@migration-task' -AllMatches -ErrorAction SilentlyContinue
            }
        )
        if ($unresolvedSvelteTasks.Count -gt 0) {
            throw "SvelteKit migration left unresolved legacy app-store imports or @migration-task comments: $($unresolvedSvelteTasks -join '; ')"
        }

        $migrationTasksPath = Join-Path $frontendRoot "MIGRATION_TASKS.md"
        if (Test-Path -LiteralPath $migrationTasksPath) {
            $migrationTasks = [System.IO.File]::ReadAllText($migrationTasksPath)
            $knownTasks = @(
                'Migrate remaining $app/stores usages',
                'Copy page.url before mutating it',
                'CORS for static assets in development is handled by Vite'
            )
            $taskHeadings = [regex]::Matches($migrationTasks, '(?m)^### (.+)$')
            foreach ($heading in $taskHeadings) {
                $taskName = ($heading.Groups[1].Value -replace ([char]0x60), '').Trim()
                if ($knownTasks -notcontains $taskName) {
                    throw "SvelteKit generated an unreviewed migration task: $taskName"
                }
            }

            # The page.url finding is read-only in this app; the CORS finding is
            # irrelevant because Vite serves the frontend and its assets on one origin.
            Remove-Item -LiteralPath $migrationTasksPath -Force
        }

        # Wails framework and runtime must always use the exact same release.
        Invoke-Checked "bun" @("add", "--exact", "@wailsio/runtime@$wailsRuntimeVersion")

        # Remove build plugins made obsolete by the Tailwind 4 Vite integration.
        $packagePath = Join-Path $frontendRoot "package.json"
        $package = Get-Content -LiteralPath $packagePath -Raw | ConvertFrom-Json
        $obsoletePackages = @(
            "autoprefixer",
            "postcss",
            "postcss-advanced-variables",
            "postcss-calc",
            "tailwindcss-all",
            "svelte-preprocess"
        )
        $removePackages = @()
        foreach ($name in $obsoletePackages) {
            if (($null -ne $package.dependencies -and $null -ne $package.dependencies.PSObject.Properties[$name]) -or
                ($null -ne $package.devDependencies -and $null -ne $package.devDependencies.PSObject.Properties[$name])) {
                $removePackages += $name
            }
        }
        if ($removePackages.Count -gt 0) {
            Invoke-Checked "bun" (@("remove") + $removePackages)
        }

        # Replace the legacy SvelteKit aliases with standard package subpath imports.
        $package = Get-Content -LiteralPath $packagePath -Raw | ConvertFrom-Json
        $imports = [ordered]@{}
        if ($null -ne $package.imports) {
            foreach ($property in $package.imports.PSObject.Properties) {
                $imports[$property.Name] = $property.Value
            }
        }
        $imports["#components/*"] = "./src/components/*"
        $imports["#stores/*"] = "./src/stores/*"
        $imports["#types/*"] = "./src/types/*"
        $imports["#libs/*"] = "./src/libs/*"
        $package | Add-Member -NotePropertyName "imports" -NotePropertyValue ([pscustomobject]$imports) -Force
        Write-Utf8File $packagePath (($package | ConvertTo-Json -Depth 100) + [Environment]::NewLine)

        $aliasPattern = [regex]'(["''])(\$(?:components|stores|types|libs))/([^"'']+)\1'
        $aliasEvaluator = [System.Text.RegularExpressions.MatchEvaluator]{
            param($match)
            $quote = $match.Groups[1].Value
            $alias = $match.Groups[2].Value.Substring(1)
            $target = $match.Groups[3].Value

            if ($target.EndsWith(".ts", [System.StringComparison]::OrdinalIgnoreCase)) {
                $target = $target.Substring(0, $target.Length - 3) + ".js"
            }
            elseif ([string]::IsNullOrEmpty([System.IO.Path]::GetExtension($target))) {
                if ($alias -eq "components") {
                    $target += ".svelte"
                }
                else {
                    $target += ".js"
                }
            }

            return "$quote#$alias/$target$quote"
        }

        $sourceRoot = Join-Path $frontendRoot "src"
        $sourceFiles = Get-ChildItem -LiteralPath $sourceRoot -Recurse -File |
            Where-Object { $_.Extension -in @(".svelte", ".ts", ".js", ".css") }
        foreach ($file in $sourceFiles) {
            $content = [System.IO.File]::ReadAllText($file.FullName)
            $updated = $aliasPattern.Replace($content, $aliasEvaluator)

            if ($file.Name -in @("Header.svelte", "SideNavBar.svelte", "NavLeftLayout.svelte")) {
                $updated = $updated.Replace('import { page } from "$app/stores";', 'import { page } from "$app/state";')
                $updated = $updated.Replace('$page.url.pathname', 'page.url.pathname')

                if ($file.Name -eq "Header.svelte") {
                    $headerPattern = '(?s)  export let title: string \| null = null;\s*  export let enabled = true;\s*\s*  \$: activePage =.*?  \$: activeTitle = title \?\? \$translations\.navigation\[activePage\.title\];'
                    $headerReplacement = @'
  let { title = null, enabled = true }: {
    title?: string | null;
    enabled?: boolean;
  } = $props();

  const activePage = $derived(
    webPaths.find((item) =>
      item.href === "/"
        ? page.url.pathname === "/"
        : page.url.pathname.startsWith(item.href),
    ) ?? webPaths[0],
  );
  const activeTitle = $derived(title ?? $translations.navigation[activePage.title]);
'@
                    $converted = [regex]::Replace($updated, $headerPattern, $headerReplacement, 1)
                    if ($converted -ceq $updated) {
                        throw "Could not migrate Header.svelte to SvelteKit 3 page state and Svelte runes."
                    }
                    $updated = $converted
                    $updated = '<svelte:options runes={true} />' + [Environment]::NewLine + $updated
                }
                elseif ($file.Name -eq "SideNavBar.svelte") {
                    $updated = $updated.Replace(
                        '  export let open: boolean = false;',
                        '  let { open = $bindable(false) }: { open?: boolean } = $props();'
                    )
                    if (-not $updated.Contains('$bindable(false)')) {
                        throw "Could not migrate SideNavBar.svelte open prop to a bindable rune."
                    }
                    $updated = '<svelte:options runes={true} />' + [Environment]::NewLine + $updated
                }
                else {
                    $updated = '<svelte:options runes={true} />' + [Environment]::NewLine + $updated
                }
            }

            if ($updated -cne $content) {
                Write-Utf8File $file.FullName $updated
            }
        }

        $remainingAliases = @(
            foreach ($file in $sourceFiles) {
                Select-String -LiteralPath $file.FullName -Pattern '["'']\$(components|stores|types|libs)/' -AllMatches -ErrorAction SilentlyContinue
            }
        )
        if ($remainingAliases.Count -gt 0) {
            throw "Some legacy import aliases were not migrated: $($remainingAliases -join '; ')"
        }

        # Move all SvelteKit configuration into the SvelteKit Vite plugin.
        $viteConfig = @'
import adapter from "@sveltejs/adapter-static";
import { vitePreprocess } from "@sveltejs/vite-plugin-svelte";
import { sveltekit } from "@sveltejs/kit/vite";
import tailwindcss from "@tailwindcss/vite";
import { defineConfig } from "vite";

const isDev = process.env.NODE_ENV === "dev";
const wailsPort = Number(process.env.WAILS_VITE_PORT ?? 9245);

export default defineConfig({
  plugins: [
    tailwindcss(),
    sveltekit({
      adapter: adapter({
        pages: "../backend/frontend/dist",
        assets: "../backend/frontend/dist",
        fallback: "index.html",
      }),
      preprocess: vitePreprocess({ script: true }),
    }),
  ],
  server: {
    host: "127.0.0.1",
    port: Number.isFinite(wailsPort) ? wailsPort : 9245,
    strictPort: true,
  },
  build: {
    minify: !isDev,
  },
});
'@
        Write-Utf8File (Join-Path $frontendRoot "vite.config.ts") ($viteConfig + [Environment]::NewLine)

        $legacySvelteConfig = Join-Path $frontendRoot "svelte.config.js"
        if (Test-Path -LiteralPath $legacySvelteConfig) {
            Remove-Item -LiteralPath $legacySvelteConfig -Force
        }

        # Tailwind 4 uses a CSS import, not the Tailwind 3 @tailwind directives.
        $appCssPath = Join-Path $sourceRoot "app.css"
        $appCss = [System.IO.File]::ReadAllText($appCssPath)
        $appCss = [regex]::Replace($appCss, '(?m)^[ \t]*@tailwind[ \t]+(base|components|utilities)[ \t]*;[ \t]*\r?\n', '')
        if ($appCss -notmatch '(?m)^\s*@import\s+["'']tailwindcss["''];') {
            $fontImport = [regex]::Match($appCss, '(?m)^@import[ \t]+url\([^\r\n]+\);[ \t]*\r?\n')
            if ($fontImport.Success) {
                $insertAt = $fontImport.Index + $fontImport.Length
                $appCss = $appCss.Insert($insertAt, '@import "tailwindcss";' + [Environment]::NewLine)
            }
            else {
                $appCss = '@import "tailwindcss";' + [Environment]::NewLine + $appCss
            }
        }
        # The upgrader leaves an @config reference when a JavaScript config
        # contains plugins it cannot translate. We remove that reference and
        # carry forward the project's custom animation tokens in CSS instead.
        $appCss = [regex]::Replace(
            $appCss,
            '(?m)^[ \t]*@config[ \t]+["''][^"'']*tailwind\.config\.(?:cjs|js)["''];[ \t]*\r?\n',
            ''
        )
        if ($appCss -notmatch '--animate-rotate') {
            $theme = @'
@theme {
  --animate-resetScale: 1000ms resetScale calc(250ms + (var(--reval-delay) * 100ms)) forwards;
  --animate-rotate: 1000ms rotate forwards infinite linear;

  @keyframes resetScale {
    from { transform: scale(0); }
    to { transform: scale(1); }
  }

  @keyframes rotate {
    from { transform: rotate(0deg); }
    to { transform: rotate(360deg); }
  }
}

'@
            $appCss = [regex]::Replace($appCss, '(?m)^@import\s+["'']tailwindcss["''];[ \t]*\r?\n', ('$0' + $theme), 1)
        }
        if ($appCss -notmatch '@utility[ \t]+all-initial') {
            $utilities = @'
@utility all-initial {
  all: initial;
}

@utility all-inherit {
  all: inherit;
}

@utility all-revert {
  all: revert;
}

@utility all-unset {
  all: unset;
}

'@
            $appCss += [Environment]::NewLine + $utilities
        }
        Write-Utf8File $appCssPath $appCss

        # The old JavaScript Tailwind and PostCSS configs are no longer consumed.
        foreach ($oldConfig in @("tailwind.config.cjs", "tailwind.config.js", "postcss.config.cjs", "postcss.config.js")) {
            $oldConfigPath = Join-Path $frontendRoot $oldConfig
            if (Test-Path -LiteralPath $oldConfigPath) {
                Remove-Item -LiteralPath $oldConfigPath -Force
            }
        }

        # Keep TS aligned with SvelteKit 3's generated bundler resolution and types.
        $tsconfig = @'
{
  "extends": "$app/tsconfig",
  "contentMappers": [
    {
      "package": "@sveltejs/ts-content-mapper",
      "include": ["src/**/*"]
    }
  ],
  "compilerOptions": {
    "allowJs": true,
    "checkJs": false,
    "esModuleInterop": true,
    "forceConsistentCasingInFileNames": true,
    "resolveJsonModule": true,
    "skipLibCheck": true,
    "sourceMap": true,
    "strict": true,
    "verbatimModuleSyntax": true
  },
  "include": [
    "src",
    "test",
    "*"
  ],
  "exclude": [
    "node_modules/**"
  ]
}
'@
        Write-Utf8File (Join-Path $frontendRoot "tsconfig.json") ($tsconfig + [Environment]::NewLine)

        # Regenerate Bun's lockfile from the final manifest after every migration.
        Invoke-Checked "bun" @("install")

        $finalPackage = Get-Content -LiteralPath $packagePath -Raw | ConvertFrom-Json
        Write-Host ([Environment]::NewLine + "Frontend versions after migration:")
        Write-Host "  SvelteKit: $($finalPackage.devDependencies.'@sveltejs/kit')"
        Write-Host "  Svelte: $($finalPackage.devDependencies.svelte)"
        Write-Host "  Vite: $($finalPackage.devDependencies.vite)"
        Write-Host "  Svelte Vite plugin: $($finalPackage.devDependencies.'@sveltejs/vite-plugin-svelte')"
        Write-Host "  Tailwind CSS: $($finalPackage.devDependencies.tailwindcss)"
        Write-Host "  Tailwind Vite plugin: $($finalPackage.devDependencies.'@tailwindcss/vite')"
        Write-Host "  Wails runtime: $($finalPackage.dependencies.'@wailsio/runtime')"
        Write-Host "Wails Go module: $wailsVersion"
    }
    finally {
        Pop-Location
    }
}
finally {
    Pop-Location
}
)
            foreach ($heading in $taskHeadings) {
                if ($knownTasks -notcontains $heading.Groups[1].Value.Trim()) {
                    throw "SvelteKit generated an unreviewed migration task: $($heading.Groups[1].Value)"
                }
            }
            Remove-Item -LiteralPath $migrationTasksPath -Force
        }

        # Wails framework and runtime must always use the exact same release.
        Invoke-Checked "bun" @("add", "--exact", "@wailsio/runtime@$wailsRuntimeVersion")

        # Remove build plugins made obsolete by the Tailwind 4 Vite integration.
        $packagePath = Join-Path $frontendRoot "package.json"
        $package = Get-Content -LiteralPath $packagePath -Raw | ConvertFrom-Json
        $obsoletePackages = @(
            "autoprefixer",
            "postcss",
            "postcss-advanced-variables",
            "postcss-calc",
            "tailwindcss-all",
            "svelte-preprocess"
        )
        $removePackages = @()
        foreach ($name in $obsoletePackages) {
            if (($null -ne $package.dependencies -and $null -ne $package.dependencies.PSObject.Properties[$name]) -or
                ($null -ne $package.devDependencies -and $null -ne $package.devDependencies.PSObject.Properties[$name])) {
                $removePackages += $name
            }
        }
        if ($removePackages.Count -gt 0) {
            Invoke-Checked "bun" (@("remove") + $removePackages)
        }

        # Replace the legacy SvelteKit aliases with standard package subpath imports.
        $package = Get-Content -LiteralPath $packagePath -Raw | ConvertFrom-Json
        $imports = [ordered]@{}
        if ($null -ne $package.imports) {
            foreach ($property in $package.imports.PSObject.Properties) {
                $imports[$property.Name] = $property.Value
            }
        }
        $imports["#components/*"] = "./src/components/*"
        $imports["#stores/*"] = "./src/stores/*"
        $imports["#types/*"] = "./src/types/*"
        $imports["#libs/*"] = "./src/libs/*"
        $package | Add-Member -NotePropertyName "imports" -NotePropertyValue ([pscustomobject]$imports) -Force
        Write-Utf8File $packagePath (($package | ConvertTo-Json -Depth 100) + [Environment]::NewLine)

        $aliasPattern = [regex]'(["''])(\$(?:components|stores|types|libs))/([^"'']+)\1'
        $aliasEvaluator = [System.Text.RegularExpressions.MatchEvaluator]{
            param($match)
            $quote = $match.Groups[1].Value
            $alias = $match.Groups[2].Value.Substring(1)
            $target = $match.Groups[3].Value

            if ($target.EndsWith(".ts", [System.StringComparison]::OrdinalIgnoreCase)) {
                $target = $target.Substring(0, $target.Length - 3) + ".js"
            }
            elseif ([string]::IsNullOrEmpty([System.IO.Path]::GetExtension($target))) {
                if ($alias -eq "components") {
                    $target += ".svelte"
                }
                else {
                    $target += ".js"
                }
            }

            return "$quote#$alias/$target$quote"
        }

        $sourceRoot = Join-Path $frontendRoot "src"
        $sourceFiles = Get-ChildItem -LiteralPath $sourceRoot -Recurse -File |
            Where-Object { $_.Extension -in @(".svelte", ".ts", ".js", ".css") }
        foreach ($file in $sourceFiles) {
            $content = [System.IO.File]::ReadAllText($file.FullName)
            $updated = $aliasPattern.Replace($content, $aliasEvaluator)

            if ($file.Name -in @("Header.svelte", "SideNavBar.svelte", "NavLeftLayout.svelte")) {
                $updated = $updated.Replace('import { page } from "$app/stores";', 'import { page } from "$app/state";')
                $updated = $updated.Replace('$page.url.pathname', 'page.url.pathname')

                if ($file.Name -eq "Header.svelte") {
                    $headerPattern = '(?s)  export let title: string \| null = null;\s*  export let enabled = true;\s*\s*  \$: activePage =.*?  \$: activeTitle = title \?\? \$translations\.navigation\[activePage\.title\];'
                    $headerReplacement = @'
  let { title = null, enabled = true }: {
    title?: string | null;
    enabled?: boolean;
  } = $props();

  const activePage = $derived(
    webPaths.find((item) =>
      item.href === "/"
        ? page.url.pathname === "/"
        : page.url.pathname.startsWith(item.href),
    ) ?? webPaths[0],
  );
  const activeTitle = $derived(title ?? $translations.navigation[activePage.title]);
'@
                    $converted = [regex]::Replace($updated, $headerPattern, $headerReplacement, 1)
                    if ($converted -ceq $updated) {
                        throw "Could not migrate Header.svelte to SvelteKit 3 page state and Svelte runes."
                    }
                    $updated = $converted
                    $updated = '<svelte:options runes={true} />' + [Environment]::NewLine + $updated
                }
                elseif ($file.Name -eq "SideNavBar.svelte") {
                    $updated = $updated.Replace(
                        '  export let open: boolean = false;',
                        '  let { open = $bindable(false) }: { open?: boolean } = $props();'
                    )
                    if (-not $updated.Contains('$bindable(false)')) {
                        throw "Could not migrate SideNavBar.svelte open prop to a bindable rune."
                    }
                    $updated = '<svelte:options runes={true} />' + [Environment]::NewLine + $updated
                }
                else {
                    $updated = '<svelte:options runes={true} />' + [Environment]::NewLine + $updated
                }
            }

            if ($updated -cne $content) {
                Write-Utf8File $file.FullName $updated
            }
        }

        $remainingAliases = @(
            foreach ($file in $sourceFiles) {
                Select-String -LiteralPath $file.FullName -Pattern '["'']\$(components|stores|types|libs)/' -AllMatches -ErrorAction SilentlyContinue
            }
        )
        if ($remainingAliases.Count -gt 0) {
            throw "Some legacy import aliases were not migrated: $($remainingAliases -join '; ')"
        }

        # Move all SvelteKit configuration into the SvelteKit Vite plugin.
        $viteConfig = @'
import adapter from "@sveltejs/adapter-static";
import { vitePreprocess } from "@sveltejs/vite-plugin-svelte";
import { sveltekit } from "@sveltejs/kit/vite";
import tailwindcss from "@tailwindcss/vite";
import { defineConfig } from "vite";

const isDev = process.env.NODE_ENV === "dev";
const wailsPort = Number(process.env.WAILS_VITE_PORT ?? 9245);

export default defineConfig({
  plugins: [
    tailwindcss(),
    sveltekit({
      adapter: adapter({
        pages: "../backend/frontend/dist",
        assets: "../backend/frontend/dist",
        fallback: "index.html",
      }),
      preprocess: vitePreprocess({ script: true }),
    }),
  ],
  server: {
    host: "127.0.0.1",
    port: Number.isFinite(wailsPort) ? wailsPort : 9245,
    strictPort: true,
  },
  build: {
    minify: !isDev,
  },
});
'@
        Write-Utf8File (Join-Path $frontendRoot "vite.config.ts") ($viteConfig + [Environment]::NewLine)

        $legacySvelteConfig = Join-Path $frontendRoot "svelte.config.js"
        if (Test-Path -LiteralPath $legacySvelteConfig) {
            Remove-Item -LiteralPath $legacySvelteConfig -Force
        }

        # Tailwind 4 uses a CSS import, not the Tailwind 3 @tailwind directives.
        $appCssPath = Join-Path $sourceRoot "app.css"
        $appCss = [System.IO.File]::ReadAllText($appCssPath)
        $appCss = [regex]::Replace($appCss, '(?m)^[ \t]*@tailwind[ \t]+(base|components|utilities)[ \t]*;[ \t]*\r?\n', '')
        if ($appCss -notmatch '(?m)^\s*@import\s+["'']tailwindcss["''];') {
            $fontImport = [regex]::Match($appCss, '(?m)^@import[ \t]+url\([^\r\n]+\);[ \t]*\r?\n')
            if ($fontImport.Success) {
                $insertAt = $fontImport.Index + $fontImport.Length
                $appCss = $appCss.Insert($insertAt, '@import "tailwindcss";' + [Environment]::NewLine)
            }
            else {
                $appCss = '@import "tailwindcss";' + [Environment]::NewLine + $appCss
            }
        }
        # The upgrader leaves an @config reference when a JavaScript config
        # contains plugins it cannot translate. We remove that reference and
        # carry forward the project's custom animation tokens in CSS instead.
        $appCss = [regex]::Replace(
            $appCss,
            '(?m)^[ \t]*@config[ \t]+["''][^"'']*tailwind\.config\.(?:cjs|js)["''];[ \t]*\r?\n',
            ''
        )
        if ($appCss -notmatch '--animate-rotate') {
            $theme = @'
@theme {
  --animate-resetScale: 1000ms resetScale calc(250ms + (var(--reval-delay) * 100ms)) forwards;
  --animate-rotate: 1000ms rotate forwards infinite linear;

  @keyframes resetScale {
    from { transform: scale(0); }
    to { transform: scale(1); }
  }

  @keyframes rotate {
    from { transform: rotate(0deg); }
    to { transform: rotate(360deg); }
  }
}

'@
            $appCss = [regex]::Replace($appCss, '(?m)^@import\s+["'']tailwindcss["''];[ \t]*\r?\n', ('$0' + $theme), 1)
        }
        if ($appCss -notmatch '@utility[ \t]+all-initial') {
            $utilities = @'
@utility all-initial {
  all: initial;
}

@utility all-inherit {
  all: inherit;
}

@utility all-revert {
  all: revert;
}

@utility all-unset {
  all: unset;
}

'@
            $appCss += [Environment]::NewLine + $utilities
        }
        Write-Utf8File $appCssPath $appCss

        # The old JavaScript Tailwind and PostCSS configs are no longer consumed.
        foreach ($oldConfig in @("tailwind.config.cjs", "tailwind.config.js", "postcss.config.cjs", "postcss.config.js")) {
            $oldConfigPath = Join-Path $frontendRoot $oldConfig
            if (Test-Path -LiteralPath $oldConfigPath) {
                Remove-Item -LiteralPath $oldConfigPath -Force
            }
        }

        # Keep TS aligned with SvelteKit 3's generated bundler resolution and types.
        $tsconfig = @'
{
  "extends": "$app/tsconfig",
  "contentMappers": [
    {
      "package": "@sveltejs/ts-content-mapper",
      "include": ["src/**/*"]
    }
  ],
  "compilerOptions": {
    "allowJs": true,
    "checkJs": false,
    "esModuleInterop": true,
    "forceConsistentCasingInFileNames": true,
    "resolveJsonModule": true,
    "skipLibCheck": true,
    "sourceMap": true,
    "strict": true,
    "verbatimModuleSyntax": true
  },
  "include": [
    "src",
    "test",
    "*"
  ],
  "exclude": [
    "node_modules/**"
  ]
}
'@
        Write-Utf8File (Join-Path $frontendRoot "tsconfig.json") ($tsconfig + [Environment]::NewLine)

        # Regenerate Bun's lockfile from the final manifest after every migration.
        Invoke-Checked "bun" @("install")

        $finalPackage = Get-Content -LiteralPath $packagePath -Raw | ConvertFrom-Json
        Write-Host ([Environment]::NewLine + "Frontend versions after migration:")
        Write-Host "  SvelteKit: $($finalPackage.devDependencies.'@sveltejs/kit')"
        Write-Host "  Svelte: $($finalPackage.devDependencies.svelte)"
        Write-Host "  Vite: $($finalPackage.devDependencies.vite)"
        Write-Host "  Svelte Vite plugin: $($finalPackage.devDependencies.'@sveltejs/vite-plugin-svelte')"
        Write-Host "  Tailwind CSS: $($finalPackage.devDependencies.tailwindcss)"
        Write-Host "  Tailwind Vite plugin: $($finalPackage.devDependencies.'@tailwindcss/vite')"
        Write-Host "  Wails runtime: $($finalPackage.dependencies.'@wailsio/runtime')"
        Write-Host "Wails Go module: $wailsVersion"
    }
    finally {
        Pop-Location
    }
}
finally {
    Pop-Location
}
