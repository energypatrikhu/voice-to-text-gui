<svelte:options runes={true} />
<script lang="ts">
  let {
    name = undefined,
    cols = undefined,
    rows = undefined,
    placeholder = undefined,
    disabled = false,
    required = false,
    value = $bindable(""),
    class: className = "",
    onkeyup,
    onkeydown,
    oninput,
  }: {
    name?: string;
    cols?: number;
    rows?: number;
    placeholder?: string;
    disabled?: boolean;
    required?: boolean;
    value?: string;
    class?: string;
    onkeyup?: (event: KeyboardEvent) => void;
    onkeydown?: (event: KeyboardEvent) => void;
    oninput?: (event: Event) => void;
  } = $props();
</script>

<textarea
  class="{className} text-white border rounded-md border-neutral-500 w-full py-1 px-3 grow outline-hidden bg-transparent resize-none"
  {name}
  {cols}
  {rows}
  {placeholder}
  {disabled}
  {required}
  {onkeyup}
  {onkeydown}
  {oninput}
  bind:value
></textarea>
