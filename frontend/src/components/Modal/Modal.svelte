<script lang="ts">
  import Svg from "$components/Svg.svelte";
  import { scale } from "svelte/transition";

  export let header: string = "";
  export let loading: boolean = false;

  let _class = "";
  export { _class as class };
</script>

<form
  class="modal-surface {_class} relative max-h-full max-w-full w-[30rem] overflow-hidden p-2"
  on:submit|preventDefault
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
  <div class="flex flex-col items-stretch gap-3 p-3 text-left text-sm">
    <slot />
  </div>
</form>
