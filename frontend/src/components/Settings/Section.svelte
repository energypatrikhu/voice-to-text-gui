<script lang="ts">
  export let id: string | undefined = undefined;
  export let useSplitterLine = true;
</script>

<section {id} class="settings-section" class:without-splitter={!useSplitterLine}>
  <header class="settings-section-heading">
    <div>
      <h2><slot name="title" /></h2>
      <p><slot name="description" /></p>
    </div>
    <div class="settings-section-extra"><slot name="extra" /></div>
  </header>
  <div class="settings-section-content">
    <slot name="content" />
  </div>
</section>
