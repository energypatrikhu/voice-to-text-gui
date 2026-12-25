<script lang="ts">
  import { afterNavigate } from "$app/navigation";
  import {
    clientHeight,
    clientWidth,
    offsetHeight,
    offsetWidth,
  } from "#stores/windowSizes.js";
  import { afterUpdate, onDestroy, onMount } from "svelte";
  import { fade } from "svelte/transition";

  export let transition = true;

  let loading = true;

  onMount(() => loading = false);

  afterNavigate(({ shallow, type }) => {
    if (shallow && type === 'goto') return;

    return loading = false;
  });

  afterUpdate(() => {
    if (loading) loading = false;
  });

  onDestroy(() => loading = true);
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
      ><slot></slot></div>
    {/if}
  {:else}
    <div class="app-main-inner"><slot></slot></div>
  {/if}
</main>
