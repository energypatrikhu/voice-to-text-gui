<svelte:options runes={true} />
<script lang="ts">
  import type { Snippet } from "svelte";

  let {
    alignPosition = "left",
    textPosition = "after",
    text = "",
    labelClass = "",
    textClass = "",
    children,
  }: {
    alignPosition?: "left" | "center" | "right";
    textPosition?: "before" | "after";
    text?: string;
    labelClass?: string;
    textClass?: string;
    children: Snippet;
  } = $props();

  let alignmentClass = $derived(
    alignPosition === "left" ? "justify-start"
      : alignPosition === "right" ? "justify-end"
      : alignPosition === "center" ? "justify-center"
      : "justify-start",
  );
</script>

<label class="flex {alignmentClass} items-center flex-row w-full {labelClass}">
  {#if textPosition === "before"}
    <span class="mr-1 {textClass}">{text}</span>
  {/if}
  <div>
    {@render children()}
  </div>
  {#if textPosition === "after"}
    <span class="ml-1 {textClass}">{text}</span>
  {/if}
</label>
