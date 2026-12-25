<script lang="ts">
  import { page } from "$app/state";
  import NavButton from "$components/Navigation/NavButton.svelte";
  import { webPaths } from "$libs/webPaths";
  import translations from "$stores/translations";

  const pathname = $derived(page.url.pathname);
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
