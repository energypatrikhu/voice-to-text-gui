<script lang="ts">
  import { Events } from "@wailsio/runtime";
  import { onMount } from "svelte";
  import Button from "#components/Modal/Button.svelte";
  import Input from "#components/Modal/Input.svelte";
  import Modal from "#components/Modal/Modal.svelte";
  import config from "#stores/config.js";
  import translations from "#stores/translations.js";
  import { invokeDesktop } from "#libs/backend.js";

  export let actionMode:
    | "add-shortcut"
    | "edit-shortcut"
    | "remove-shortcut"
    | "none";
  export let indexToModify: number;

  let buttons: string[] =
    indexToModify !== -1
      ? [...$config.input.keyboardShortcuts[indexToModify].shortcut]
      : [];
  let outputPrefix =
    (indexToModify !== -1
      ? $config.input.keyboardShortcuts[indexToModify].outputPrefix
      : "") ?? "";
  let recording = false;
  let captureError = "";

  $: isHungarian = $config.feedback.language === "hu";
  $: title = actionMode !== "none"
    ? $translations.settings.input.keyboardShortcuts.modal.titles[actionMode]
    : "";

  const modifierOrder = ["ctrl", "alt", "shift", "win"];

  function orderedKeys(keys: string[]): string[] {
    const unique = [...new Set(keys)];
    return [
      ...modifierOrder.filter((key) => unique.includes(key)),
      ...unique.filter((key) => !modifierOrder.includes(key)).sort(),
    ];
  }

  function startRecording() {
    if (recording || actionMode === "remove-shortcut") return;
    captureError = "";
    recording = true;
    invokeDesktop("SetShortcutRecording", true);
  }

  function stopRecording() {
    if (!recording) return;
    recording = false;
    invokeDesktop("SetShortcutRecording", false);
  }

  function blockRecordedKeys(event: KeyboardEvent) {
    if (!recording) return;
    event.preventDefault();
    event.stopPropagation();
  }

  function saveShortcut() {
    if (buttons.length === 0) return;
    const shortcut = {
      outputPrefix: outputPrefix.trim() !== "" ? outputPrefix.trim() : null,
      shortcut: orderedKeys(buttons),
    };

    config.update((current) => {
      const currentShortcuts = current.input.keyboardShortcuts;
      const keyboardShortcuts =
        actionMode === "add-shortcut"
          ? [...currentShortcuts, shortcut]
          : currentShortcuts.map((entry, index) =>
              index === indexToModify ? shortcut : entry,
            );

      return {
        ...current,
        input: {
          ...current.input,
          keyboardShortcuts,
        },
      };
    });

    actionMode = "none";
  }

  function removeShortcut() {
    config.update((current) => ({
      ...current,
      input: {
        ...current.input,
        keyboardShortcuts: current.input.keyboardShortcuts.filter(
          (_entry, index) => index !== indexToModify,
        ),
      },
    }));
    actionMode = "none";
  }

  onMount(() => {
    const unsubscribe = Events.On("shortcut:captured", (event) => {
      if (!recording) return;
      const captured = event.data as string[];
      if (Array.isArray(captured) && captured.length > 0) {
        buttons = orderedKeys(captured);
      } else {
        captureError = isHungarian
          ? "Nem sikerült rögzíteni a billentyűkombinációt."
          : "Could not capture that key combination.";
      }
      stopRecording();
    });

    return () => {
      unsubscribe();
      if (recording) {
        invokeDesktop("SetShortcutRecording", false);
      }
    };
  });
</script>

<svelte:window on:keydown={blockRecordedKeys} />

<!-- svelte-ignore a11y-click-events-have-key-events -->
<!-- svelte-ignore a11y-no-static-element-interactions -->
<div
  class="modal-overlay"
  on:click|self={() => {
    stopRecording();
    actionMode = "none";
  }}
>
  <Modal header={title}>
    <label class="modal-field">
      <span>{$translations.settings.input.keyboardShortcuts.modal.prefix}</span>
      <Input
        placeholder={$translations.states.none}
        bind:value={outputPrefix}
        disabled={actionMode === "remove-shortcut"}
      />
    </label>

    <div class="shortcut-recorder">
      <span class="shortcut-recorder-label">
        {$translations.settings.input.keyboardShortcuts.modal.shortcut}
      </span>
      <div class="shortcut-recorder-display">
        {#if buttons.length > 0}
          <div class="key-sequence">
            {#each buttons as key, index}
              {#if index > 0}<span class="key-separator">+</span>{/if}
              <kbd>{key}</kbd>
            {/each}
          </div>
        {:else}
          <span class="shortcut-recorder-empty">
            {isHungarian ? "Nincs hozzárendelve" : "No shortcut recorded"}
          </span>
        {/if}
      </div>

      {#if actionMode !== "remove-shortcut"}
        <Button
          class="shortcut-record-button"
          type="button"
          disabled={recording}
          on:click={startRecording}
        >
          {isHungarian ? "Billentyű rögzítése" : "Record shortcut"}
        </Button>
        {#if recording}
          <Button
            class="shortcut-cancel-recording"
            type="button"
            btnType="cancel"
            on:click={stopRecording}
          >
            {isHungarian ? "Mégse" : "Cancel recording"}
          </Button>
        {/if}
        <p class="shortcut-recorder-hint">
          {recording
            ? (isHungarian
                ? "Nyomd le egyszerre a kívánt billentyűket vagy az oldalsó egérgombot."
                : "Press the desired key combination or a mouse side button.")
            : (isHungarian
                ? "A Rögzítés gombra kattintás után nyomd le a kombinációt."
                : "Click Record, then press the key combination.")}
        </p>
        {#if captureError}
          <p class="shortcut-recorder-error">{captureError}</p>
        {/if}
      {/if}
    </div>

    <div class="modal-actions">
      {#if actionMode === "remove-shortcut"}
        <Button type="button" on:click={removeShortcut}>
          {$translations.buttons.remove}
        </Button>
      {:else}
        <Button type="button" disabled={buttons.length === 0 || recording} on:click={saveShortcut}>
          {$translations.buttons.save}
        </Button>
      {/if}
      <Button
        type="button"
        btnType="cancel"
        on:click={() => {
          stopRecording();
          actionMode = "none";
        }}
      >
        {$translations.buttons.cancel}
      </Button>
    </div>
  </Modal>
</div>
