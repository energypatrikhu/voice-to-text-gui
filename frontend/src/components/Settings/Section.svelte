<svelte:options runes={true} />
<script lang="ts">
  import type { Snippet } from "svelte";

  let {
    id = undefined,
    useSplitterLine = true,
    title,
    description,
    extra,
    content,
  }: {
    id?: string;
    useSplitterLine?: boolean;
    title?: Snippet;
    description?: Snippet;
    extra?: Snippet;
    content?: Snippet;
  } = $props();
</script>

<section
  {id}
  class={["settings-section", { "without-splitter": !useSplitterLine }]}
>
  <header class="settings-section-heading">
    <div>
      <h2>{@render title?.()}</h2>
      <p>{@render description?.()}</p>
    </div>
    <div class="settings-section-extra">{@render extra?.()}</div>
  </header>
  <div class="settings-section-content">
    {@render content?.()}
  </div>
</section>
