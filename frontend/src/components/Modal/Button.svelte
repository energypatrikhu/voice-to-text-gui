<svelte:options runes={true} />
<script lang="ts">
  import type { Snippet } from "svelte";
  import Svg from "#components/Svg.svelte";
  import { scale } from "svelte/transition";

  let {
    class: className = "",
    disabled = false,
    loading = false,
    btnType = "submit",
    type = undefined,
    onclick,
    children,
  }: {
    class?: string;
    disabled?: boolean;
    loading?: boolean;
    btnType?: "submit" | "cancel";
    type?: "submit" | "button" | "reset" | null;
    onclick?: (event: MouseEvent) => void;
    children: Snippet;
  } = $props();
</script>

<button
  {onclick}
  class="rounded-lg border py-2 px-3 text-xs font-semibold outline-hidden transition-all duration-150 disabled:cursor-not-allowed disabled:opacity-45 {btnType === 'submit'
    ? 'border-blue-400/20 bg-blue-600 text-white hover:bg-blue-500'
    : 'border-red-400/20 bg-red-500/10 text-red-200 hover:bg-red-500/20'} {className}"
  {type}
  {disabled}
>
  {@render children()}
  {#if loading}
    <span transition:scale|local class="ml-1 inline-flex">
      <Svg class="w-4 h-4" svgClass="animate-rotate" icon="mdiAutorenew" />
    </span>
  {/if}
</button>
