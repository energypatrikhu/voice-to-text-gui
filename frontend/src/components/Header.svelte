<script lang="ts">
  import { page } from "$app/stores";
  import Svg from "$components/Svg.svelte";
  import app from "$stores/app";
  import translations from "$stores/translations";
  import { webPaths } from "$libs/webPaths";

  export let title: string | null = null;
  export let enabled = true;

  $: activePage =
    webPaths.find((item) =>
      item.href === "/"
        ? $page.url.pathname === "/"
        : $page.url.pathname.startsWith(item.href),
    ) ?? webPaths[0];
  $: activeTitle = title ?? $translations.navigation[activePage.title];
</script>

<svelte:head>
  <title>{activeTitle} · Voice To Text</title>
</svelte:head>

{#if enabled}
  <header class="app-header">
    <div class="app-header-inner">
      <a href="/" class="app-brand" aria-label="Voice To Text home">
        <span class="brand-mark" aria-hidden="true">
          <span></span><span></span><span></span><span></span><span></span>
        </span>
        <span class="brand-copy">
          <strong>voice<span>to</span>text</strong>
          <small>LOCAL DICTATION</small>
        </span>
      </a>

      <nav class="primary-nav" aria-label="Main navigation">
        {#each webPaths.filter((item) => item.enabled) as navElement}
          <a
            href={navElement.href}
            class:active={activePage.href === navElement.href}
            aria-current={activePage.href === navElement.href ? "page" : undefined}
          >
            <Svg class="nav-icon" icon={navElement.icon} />
            <span>{$translations.navigation[navElement.title]}</span>
          </a>
        {/each}
      </nav>

      <div class="header-runtime">
        <span class="runtime-indicator" class:starting={!$app.ready}></span>
        <span>{$app.ready ? "READY" : "STARTING"}</span>
        <span class="runtime-divider">/</span>
        <span class="runtime-version">v{$app.appVersion || "—"}</span>
      </div>
    </div>
  </header>
{/if}
