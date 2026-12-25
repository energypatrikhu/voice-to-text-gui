<svelte:options runes={true} />
<script lang="ts">
  import type { Snippet } from "svelte";

  let {
    left,
    center,
    right,
  }: {
    left?: Snippet;
    center?: Snippet;
    right?: Snippet;
  } = $props();
</script>

<div class="flex flex-row justify-between px-3 z-50 bg-neutral-700 fixed w-screen">
  <div class="btn-group">
    {@render left?.()}
  </div>
  <div class="btn-group">
    {@render center?.()}
  </div>
  <div class="btn-group">
    {@render right?.()}
  </div>
</div>

<style>
  .btn-group > :global(*) {
    display: flex;
    flex-direction: row;
  }
</style>
