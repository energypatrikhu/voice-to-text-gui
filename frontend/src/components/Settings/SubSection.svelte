<svelte:options runes={true} />
<script lang="ts">
  import type { Snippet } from "svelte";

  let {
    connectedSubSection = false,
    wide = false,
    title,
    description,
    content,
  }: {
    connectedSubSection?: boolean;
    wide?: boolean;
    title?: Snippet;
    description?: Snippet;
    content?: Snippet;
  } = $props();
</script>

<div class={["setting-row", { connected: connectedSubSection, wide }]}>
  <div class="setting-row-copy">
    <div>{@render title?.()}</div>
    <div>{@render description?.()}</div>
  </div>
  <div class={["setting-row-control", { wide }]}>
    {@render content?.()}
  </div>
</div>
