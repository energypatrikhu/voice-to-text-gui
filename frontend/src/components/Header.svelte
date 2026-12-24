<script lang="ts">
  import { page } from "$app/stores";
  import Svg from "$components/Svg.svelte";
  import app from "$stores/app";
  import translations from "$stores/translations";
  import { webPaths } from "$libs/webPaths";

  export let title: string | null = null;
  export let enabled = true;

  let mobileMenuOpen = false;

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
  <aside class:open={mobileMenuOpen} class="app-sidebar">
    <a href="/" class="app-brand" on:click={() => (mobileMenuOpen = false)}>
      <div class="brand-mark" aria-hidden="true">
        <span></span><span></span><span></span><span></span><span></span>
      </div>
      <div>
        <span class="brand-name">Voice To Text</span>
        <span class="brand-caption">SPEECH WORKSPACE</span>
      </div>
    </a>

    <div class="sidebar-label">Workspace</div>
    <nav aria-label="Main navigation">
      {#each webPaths.filter((item) => item.enabled) as navElement}
        <a
          href={navElement.href}
          class="app-nav-link"
          class:active={activePage.href === navElement.href}
          aria-current={activePage.href === navElement.href ? "page" : undefined}
          on:click={() => (mobileMenuOpen = false)}
        >
          <Svg class="nav-icon" icon={navElement.icon} />
          <span>{$translations.navigation[navElement.title]}</span>
        </a>
      {/each}
    </nav>

    <div class="sidebar-footer">
      <span class="sidebar-status-dot"></span>
      <div class="sidebar-footer-copy">
        <strong>{$app.ready ? "Desktop app ready" : "Starting application"}</strong>
        <small>Version {$app.appVersion || "—"}</small>
      </div>
    </div>
  </aside>

  {#if mobileMenuOpen}
    <button
      type="button"
      class="sidebar-backdrop"
      aria-label="Close navigation"
      on:click={() => (mobileMenuOpen = false)}
    ></button>
  {/if}

  <header class="app-topbar">
    <div class="topbar-leading">
      <button
        type="button"
        class="mobile-menu-button"
        aria-label="Open navigation"
        aria-expanded={mobileMenuOpen}
        on:click={() => (mobileMenuOpen = !mobileMenuOpen)}
      >
        <Svg class="w-5 h-5" icon="mdiMenu" />
      </button>
      <div>
        <span class="topbar-eyebrow">VOICE TO TEXT</span>
        <span class="topbar-title">{activeTitle}</span>
      </div>
    </div>

    <div class="topbar-trailing">
      <span class="processing-badge">
        <span class="processing-dot"></span>
        ON-DEVICE PROCESSING
      </span>
      <span class="topbar-version">{$app.appVersion}</span>
    </div>
  </header>
{/if}
