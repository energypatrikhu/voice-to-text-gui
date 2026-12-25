<svelte:options runes={true} />
<script lang="ts">
  import { page } from "$app/state";
  import NavButton from "#components/Navigation/NavButton.svelte";
  import { webPaths } from "#libs/webPaths.js";
  import translations from "#stores/translations.js";

  let pathname = $derived(page.url.pathname);
</script>

{#each webPaths as navElement}
  <NavButton
    title={$translations.navigation[navElement.title]}
    href={navElement.href}
    rel={navElement.external ? "external" : ""}
    icon={navElement.icon ?? ""}
    iconPos="before"
    active={navElement.href !== "/"
      ? pathname.startsWith(navElement.href)
      : pathname === navElement.href}
  />
{/each}
