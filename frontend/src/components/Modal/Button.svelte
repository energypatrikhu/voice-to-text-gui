<script lang="ts">
  import Svg from "#components/Svg.svelte";
  import { scale } from "svelte/transition";

  export { _class as class };
  export let disabled: boolean = false;
  export let loading: boolean = false;
  export let btnType: "submit" | "cancel" = "submit";
  export let type: "submit" | "button" | "reset" | null | undefined = undefined;

  let _class = "";
</script>

<button
  on:click
  class="rounded-lg border py-2 px-3 text-xs font-semibold outline-hidden transition-all duration-150 disabled:cursor-not-allowed disabled:opacity-45 {btnType === 'submit'
    ? 'border-blue-400/20 bg-blue-600 text-white hover:bg-blue-500'
    : 'border-red-400/20 bg-red-500/10 text-red-200 hover:bg-red-500/20'} {_class}"
  {type}
  {disabled}
>
  <slot />
  {#if loading}
    <span transition:scale|local class="ml-1 inline-flex">
      <Svg class="w-4 h-4" svgClass="animate-rotate" icon="mdiAutorenew" />
    </span>
  {/if}
</button>
