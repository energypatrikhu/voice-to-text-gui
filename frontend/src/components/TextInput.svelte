<svelte:options runes={true} />
<script lang="ts">
  import { debugLog } from "#libs/functions/debugLog.js";
  import { invokeDesktop } from "#libs/backend.js";
  import translations from "#stores/translations.js";
  import config from "#stores/config.js";

  let textInput = $state("");
  let isHungarian = $derived($config.feedback.language === "hu");

  function submit(event: SubmitEvent) {
    event.preventDefault();
    if (!textInput.trim()) return;
    const value = textInput;
    invokeDesktop("SubmitText", value);
    debugLog(value);
    textInput = "";
  }
</script>

<div class="flex flex-col gap-2">
  <form class="manual-entry" onsubmit={submit}>
    <span class="manual-entry-icon" aria-hidden="true">⌨</span>
    <input
      bind:value={textInput}
      aria-label={isHungarian ? "Szöveg kézi beillesztése" : "Enter text manually"}
      placeholder={isHungarian
        ? "Írj be szöveget kézi beillesztéshez…"
        : "Type text here to send it to the active window…"}
      autocomplete="off"
      spellcheck="false"
    />
    <button type="submit" disabled={!textInput.trim()}>
      <span>{isHungarian ? "Küldés" : $translations.console.input.submit}</span>
      <span aria-hidden="true">↗</span>
    </button>
  </form>
  <p class="manual-entry-caption">
    {isHungarian
      ? "A szöveg a jelenleg aktív alkalmazásba kerül."
      : "Text is inserted into the currently focused application."}
  </p>
</div>
