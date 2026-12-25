<svelte:options runes={true} />
<script lang="ts">
  type InputTypes =
    | "text"
    | "checkbox"
    | "color"
    | "date"
    | "datetime"
    | "datetime-local"
    | "email"
    | "file"
    | "search"
    | "image"
    | "number"
    | "password"
    | "radio";

  let {
    value = $bindable(""),
    checked = $bindable(false),
    files = $bindable<FileList | null | undefined>(undefined),
    alt = "",
    type = "text",
    required = false,
    disabled = false,
    placeholder = "",
    name = undefined,
    multiple = false,
    text = "",
    textPos = "after",
    textClass = "",
    labelClass = "",
    autofocus = false,
    class: className = "",
    onChanged,
    onchange,
    oninput,
    onfocus,
  }: {
    value?: any;
    checked?: boolean;
    files?: FileList | null;
    alt?: string;
    type?: InputTypes;
    required?: boolean;
    disabled?: boolean;
    placeholder?: string;
    name?: string;
    multiple?: boolean;
    text?: string;
    textPos?: "before" | "after";
    textClass?: string;
    labelClass?: string;
    autofocus?: boolean;
    class?: string;
    onChanged?: (value: any) => void;
    onchange?: (event: Event) => void;
    oninput?: (event: Event) => void;
    onfocus?: (event: FocusEvent) => void;
  } = $props();

  function handleChange(event: Event) {
    const target = event.currentTarget as HTMLInputElement;
    onChanged?.(JSON.parse(target.value ?? ""));
    onchange?.(event);
  }
</script>

<label class="w-full flex flex-row items-center {labelClass}">
  {#if text !== "" && textPos === "before"}
    <span class="w-full flex justify-start ml-1 {textClass}">
      {text}
    </span>
  {/if}

  {#if type === "checkbox"}
    <!-- svelte-ignore a11y-autofocus -->
    <input
      class="input-cmn {disabled ? 'input-cmn-disabled' : ''} {className}"
      {name}
      {required}
      {disabled}
      {autofocus}
      type="checkbox"
      bind:checked
      onchange={handleChange}
      {oninput}
      {onfocus}
    />
  {:else if type === "file"}
    <!-- svelte-ignore a11y-autofocus -->
    <input
      class="input-cmn {disabled ? 'input-cmn-disabled' : ''} {className}"
      {name}
      {required}
      {disabled}
      {autofocus}
      type="file"
      bind:files
      bind:value
      {multiple}
      onchange={handleChange}
      {oninput}
      {onfocus}
    />
  {:else}
    <!-- svelte-ignore a11y-autofocus -->
    <input
      class="input-cmn {disabled ? 'input-cmn-disabled' : ''} {className}"
      {name}
      {required}
      {disabled}
      {autofocus}
      type={type}
      {placeholder}
      bind:value
      {alt}
      {multiple}
      onchange={handleChange}
      {oninput}
      {onfocus}
    />
  {/if}

  {#if text !== "" && textPos === "after"}
    <span class="w-full flex justify-start ml-1 {textClass}">
      {text}
    </span>
  {/if}
</label>

<style>
  .input-cmn {
    color: #fff;
    border: 1px solid #737373;
    border-radius: 0.375rem;
    padding: 0.25rem 0.75rem;
    flex-grow: 1;
    outline: 2px solid transparent;
    outline-offset: 2px;
    background-color: transparent;
  }

  .input-cmn-disabled {
    color: #a3a3a3;
  }
</style>
