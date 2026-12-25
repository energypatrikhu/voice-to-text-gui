<svelte:options runes={true} />
<script lang="ts">
  import { page } from "$app/state";
  import app from "#stores/app.js";
  import config from "#stores/config.js";
  import translations from "#stores/translations.js";
  import { updateStatus } from "#stores/update.js";
  import { invokeDesktop } from "#libs/backend.js";
  import { webPaths } from "#libs/webPaths.js";

  let {
    title = null,
    enabled = true,
  }: {
    title?: string | null;
    enabled?: boolean;
  } = $props();

  let activePage = $derived(
    webPaths.find((item) =>
      item.href === "/"
        ? page.url.pathname === "/"
        : page.url.pathname.startsWith(item.href),
    ) ?? webPaths[0],
  );
  let activeTitle = $derived(title ?? $translations.navigation[activePage.title]);
</script>

<svelte:head>
  <title>{activeTitle} · Voice To Text</title>
</svelte:head>

{#if enabled}
  <header class="app-header">
    <div class="app-header-inner">
      <a href="/" class="app-brand" aria-label="Voice To Text home">
        <span class="brand-icon" aria-hidden="true">V</span>
        <span class="brand-copy"><strong>Voice to Text</strong></span>
      </a>

      <nav class="primary-nav" aria-label="Main navigation">
        {#each webPaths.filter((item) => item.enabled) as navElement}
          <a
            href={navElement.href}
            class={{ active: activePage.href === navElement.href }}
            aria-current={activePage.href === navElement.href ? "page" : undefined}
          >
            {$translations.navigation[navElement.title]}
          </a>
        {/each}
      </nav>

      {#if $updateStatus.state === "available" || ($updateStatus.state === "error" && $updateStatus.version)}
        <button
          class="nav-update-button"
          type="button"
          onclick={() => invokeDesktop("InstallUpdate")}
          title={ $config.feedback.language === "hu" ? "Frissítés telepítése" : "Install update" }
        >
          <span class="nav-update-indicator"></span>
          {$config.feedback.language === "hu"
            ? ($updateStatus.state === "error" ? "Újrapróbálás" : "Frissítés")
            : ($updateStatus.state === "error" ? "Retry update" : "Update")}
          {#if $updateStatus.version}
            <span class="nav-update-version">v{$updateStatus.version}</span>
          {/if}
        </button>
      {:else if $updateStatus.state === "downloading" || $updateStatus.state === "ready"}
        <span class="nav-update-progress">
          {$config.feedback.language === "hu"
            ? ($updateStatus.state === "ready" ? "Újraindítás…" : "Frissítés…")
            : ($updateStatus.state === "ready" ? "Restarting…" : "Updating…")}
        </span>
      {/if}

      <div class="header-runtime" aria-label={$app.ready ? "Application ready" : "Application starting"}>
        <span class={["runtime-indicator", { starting: !$app.ready }]}></span>
        <span>{$app.ready ? "Ready" : "Starting"}</span>
        {#if $app.appVersion}
          <span class="runtime-version">v{$app.appVersion}</span>
        {/if}
      </div>
    </div>
  </header>
{/if}
