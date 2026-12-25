<svelte:options runes={true} />
<script lang="ts">
  import type { Snippet } from "svelte";
  import Svg from "#components/Svg.svelte";
  import { scale } from "svelte/transition";

  let {
    header = "",
    loading = false,
    class: className = "",
    onsubmit,
    children,
  }: {
    header?: string;
    loading?: boolean;
    class?: string;
    onsubmit?: (event: SubmitEvent) => void;
    children: Snippet;
  } = $props();

  function handleSubmit(event: SubmitEvent) {
    event.preventDefault();
    onsubmit?.(event);
  }
</script>

<form
  class="modal-surface {className} relative max-h-full max-w-full w-120 p-2"
  onsubmit={handleSubmit}
>
  {#if header !== ""}
    <div class="relative mx-2 mt-1 flex items-center justify-between border-b border-slate-600/50 px-2 pb-3 pt-2 text-left text-base font-semibold text-slate-100">
      {header}
      {#if loading}
        <span transition:scale|local class="absolute right-0">
          <Svg class="w-5 h-5" svgClass="animate-rotate" icon="mdiAutorenew" />
        </span>
      {/if}
    </div>
  {/if}
  <div class="modal-content flex flex-col items-stretch gap-3 p-3 text-left text-sm">
    {@render children()}
  </div>
</form>
