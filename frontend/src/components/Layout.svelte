<svelte:options runes={true} />
<script lang="ts">
  import type { Snippet } from "svelte";
  import { afterNavigate } from "$app/navigation";
  import {
    clientHeight,
    clientWidth,
    offsetHeight,
    offsetWidth,
  } from "#stores/windowSizes.js";
  import { onDestroy, onMount } from "svelte";
  import { fade } from "svelte/transition";

  let {
    transition = true,
    children,
  }: {
    transition?: boolean;
    children: Snippet;
  } = $props();

  let loading = $state(true);

  onMount(() => {
    loading = false;
  });

  afterNavigate(({ shallow, type }) => {
    if (shallow && type === "goto") return;

    loading = false;
  });

  onDestroy(() => {
    loading = true;
  });
</script>

<main
  bind:clientHeight={$clientHeight}
  bind:clientWidth={$clientWidth}
  bind:offsetHeight={$offsetHeight}
  bind:offsetWidth={$offsetWidth}
  class="app-main"
>
  {#if transition}
    {#if !loading}
      <div
        class="app-main-inner"
        transition:fade={{ duration: 120 }}
      >{@render children()}</div>
    {/if}
  {:else}
    <div class="app-main-inner">{@render children()}</div>
  {/if}
</main>
