<svelte:options runes={true} />
<script lang="ts">
  import Svg from "#components/Svg.svelte";
  import type { Icon } from "#types/Mdi.js";

  let {
    title,
    active,
    btnClass = "",
    icon,
    iconPos,
    iconClass = "",
    href = null,
    target = null,
    rel = null,
    onclick,
  }: {
    title: string;
    active: boolean;
    btnClass?: string;
    icon: Icon;
    iconPos: "before" | "after" | "both";
    iconClass?: string;
    href?: string | null;
    target?: string | null;
    rel?: string | null;
    onclick?: (event: MouseEvent) => void;
  } = $props();
</script>

{#if href}
  <a
    {href}
    {target}
    class="hover:bg-green-600/50 h-9 flex items-center px-3 rounded-md transition-colors duration-100 {btnClass} {(
      active
    ) ?
      'bg-green-600/25'
    : ''}"
    {rel}
    {onclick}
  >
    {#if iconPos === "before" || iconPos === "both"}
      <Svg class="w-7 h-7 pr-1 {iconClass}" {icon} />
    {/if}
    <span>{title}</span>
    {#if iconPos === "after" || iconPos === "both"}
      <Svg class="w-7 h-7 pl-1 {iconClass}" {icon} />
    {/if}
  </a>
{:else}
  <button
    type="button"
    class="hover:bg-green-600/50 h-9 flex items-center px-3 rounded-md transition-colors duration-100 {btnClass} {(
      active
    ) ?
      'bg-green-600/25'
    : ''}"
    {onclick}
  >
    {#if iconPos === "before" || iconPos === "both"}
      <Svg class="w-7 h-7 pr-1 {iconClass}" {icon} />
    {/if}
    <span>{title}</span>
    {#if iconPos === "after" || iconPos === "both"}
      <Svg class="w-7 h-7 pl-1 {iconClass}" {icon} />
    {/if}
  </button>
{/if}
