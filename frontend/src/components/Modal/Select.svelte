<svelte:options runes={true} />
<script lang="ts">
  import type { Snippet } from "svelte";

  let {
    name = undefined,
    size = undefined,
    required = undefined,
    disabled = undefined,
    value = $bindable(),
    onChanged = undefined,
    children,
  }: {
    name?: string;
    size?: number;
    required?: boolean;
    disabled?: boolean;
    value?: any;
    onChanged?: (value: any) => void;
    children: Snippet;
  } = $props();

  function selectChanged(event: Event) {
    const target = event.currentTarget as HTMLSelectElement;
    if (onChanged) onChanged(JSON.parse(target.value ?? ""));
  }
</script>

<select
  onchange={selectChanged}
  {name}
  class="{size === undefined ? 'py-1 px-3' : (
    ''
  )} pr-8 text-white border rounded-md border-neutral-500 w-full grow outline-hidden bg-transparent appearance-none"
  {size}
  {required}
  {disabled}
  bind:value
>
  {@render children()}
</select>

<style>
  select {
    background-image: linear-gradient(45deg, transparent 50%, gray 50%),
      linear-gradient(135deg, gray 50%, transparent 50%);
    background-position:
      calc(100% - 15px) 1rem,
      calc(100% - 10px) 1rem;
    background-size:
      5px 5px,
      5px 5px;
    background-repeat: no-repeat;
  }
</style>
