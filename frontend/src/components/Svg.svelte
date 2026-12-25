<svelte:options runes={true} />
<script lang="ts">
  import type { Icon } from "#types/Mdi.js";
  import * as icons from "@mdi/js";

  let {
    icon,
    svgClass = "",
    svgStyle = "",
    pathClass = "",
    pathStyle = "",
    class: className = "",
  }: {
    icon: Icon;
    svgClass?: string;
    svgStyle?: string;
    pathClass?: string;
    pathStyle?: string;
    class?: string;
  } = $props();
</script>

<div class="flex justify-center items-center {className}">
  <svg
    viewBox="0 0 24 24"
    class="fill-white w-full h-full {svgClass}"
    style={svgStyle}
  >
    <path
      class={pathClass}
      style={pathStyle}
      d={icons[icon]}
    ></path>
  </svg>
</div>
