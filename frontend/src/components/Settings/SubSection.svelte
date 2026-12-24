<script lang="ts">
  export let connectedSubSection = false;
  export let wide = false;
</script>

<div class="setting-row" class:connected={connectedSubSection} class:wide={wide}>
  <div class="setting-row-copy">
    <div><slot name="title" /></div>
    <div><slot name="description" /></div>
  </div>
  <div class="setting-row-control" class:wide>
    <slot name="content" />
  </div>
</div>
