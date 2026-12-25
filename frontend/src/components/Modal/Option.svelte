<svelte:options runes={true} />
<script lang="ts">
  import type { Snippet } from "svelte";

  let {
    value,
    selected = false,
    children,
  }: {
    value: any;
    selected?: boolean;
    children: Snippet;
  } = $props();
</script>

<option
  class="text-white bg-neutral-700 py-1 px-3"
  {value}
  {selected}
>
  {@render children()}
</option>
