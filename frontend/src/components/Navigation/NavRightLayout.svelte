<script lang="ts">
  import app from "#stores/app.js";
</script>

<div class="h-9 flex justify-center items-center overflow-hidden">
  <div class="flex flex-col">
    <span>
      <span class="font-light">App Version:</span>
      {$app.appVersion}
    </span>
    <span>
      <span class="font-light">Wails Version:</span>
      {$app.wailsVersion}
    </span>
  </div>
</div>
