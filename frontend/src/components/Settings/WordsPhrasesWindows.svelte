<svelte:options runes={true} />
<script lang="ts">
  import { onMount } from "svelte";
  import Button from "#components/Modal/Button.svelte";
  import EditItem from "#components/Settings/EditWordsPhrasesWindows.svelte";
  import Svg from "#components/Svg.svelte";
  import translations from "#stores/translations.js";
  import config from "#stores/config.js";
  import { callDesktop } from "#libs/backend.js";
  import type { ConfigOptions } from "#types/ConfigOptions.js";
  import type { AvailableWindow } from "#types/AvailableWindow.js";

  let {
    items = $bindable(),
    itemName,
    disabled = false,
    disabledText = undefined,
  }: {
    items:
      | ConfigOptions["speechRecognition"]["customWordsAndPhrases"]
      | ConfigOptions["windowAllowList"]["windows"];
    itemName: "customWordsAndPhrases" | "windows";
    disabled?: boolean;
    disabledText?: string;
  } = $props();

  let actionMode = $state<"add-item" | "edit-item" | "remove-item" | "none">("none");
  let indexToModify = $state(-1);
  let availableWindows = $state<AvailableWindow[]>([]);
  let selectedWindowPath = $state("");
  let customExecutable = $state("");
  let windowsLoading = $state(false);
  let windowsError = $state("");
  let customExecutableError = $state("");

  let isHungarian = $derived($config.feedback.language === "hu");
  let editLabel = $derived(
    itemName === "customWordsAndPhrases"
      ? $translations.settings.speechRecognition.customWordsAndPhrases.modal.titles["edit-item"]
      : $translations.settings.windowAllowList.windows.modal.titles["edit-item"],
  );
  let removeLabel = $derived(
    itemName === "customWordsAndPhrases"
      ? $translations.settings.speechRecognition.customWordsAndPhrases.modal.titles["remove-item"]
      : $translations.settings.windowAllowList.windows.modal.titles["remove-item"],
  );
  let selectedWindow = $derived(
    availableWindows.find((window) => window.executablePath === selectedWindowPath),
  );
  let selectedWindowAlreadyAllowed = $derived(
    selectedWindow ? isWindowAlreadyAllowed(selectedWindow) : true,
  );

  onMount(() => {
    if (itemName === "windows") void refreshAvailableWindows();
  });

  function isWindowAlreadyAllowed(window: AvailableWindow) {
    return items.some((item) =>
      item.toLowerCase() === window.executablePath.toLowerCase() ||
      displayExecutable(item).toLowerCase() === window.executable.toLowerCase(),
    );
  }

  async function refreshAvailableWindows() {
    windowsLoading = true;
    windowsError = "";
    try {
      availableWindows = await callDesktop<AvailableWindow[]>("ListAvailableWindows");
      const next = availableWindows.find((window) => !isWindowAlreadyAllowed(window));
      selectedWindowPath = next?.executablePath ?? availableWindows[0]?.executablePath ?? "";
    } catch (error) {
      windowsError = error instanceof Error ? error.message : String(error);
    } finally {
      windowsLoading = false;
    }
  }

  function addWindowExecutable(executablePath: string) {
    const value = executablePath.trim();
    if (!value) return;
    const executableName = displayExecutable(value).toLowerCase();
    const exists = items.some((item) =>
      item.toLowerCase() === value.toLowerCase() ||
      displayExecutable(item).toLowerCase() === executableName,
    );
    if (!exists) items = [...items, value];
  }

  function addSelectedWindow() {
    addWindowExecutable(selectedWindowPath);
    const next = availableWindows.find((window) => !isWindowAlreadyAllowed(window));
    selectedWindowPath = next?.executablePath ?? selectedWindowPath;
  }

  function addCustomExecutable() {
    const value = customExecutable.trim();
    customExecutableError = "";
    if (!value) return;

    if (!/\.exe$/i.test(value)) {
      customExecutableError = isHungarian
        ? "Adj meg egy .exe fájlt vagy teljes elérési utat."
        : "Enter an .exe filename or full path.";
      return;
    }

    addWindowExecutable(value);
    customExecutable = "";
  }

  function displayExecutable(value: string) {
    return value.split(/[\\/]/).filter(Boolean).pop() ?? value;
  }
</script>

<div class="data-list-component">
  {#if disabled}
    <div class="list-disabled-note" role="status">
      <Svg icon="mdiInformationOutline" class="list-note-icon" />
      <span>{$translations.states.disabled}</span>
      <span class="list-disabled-detail">
        {disabledText ?? $translations.settings.windowAllowList.this.name}
      </span>
    </div>
  {/if}

  {#if itemName === "windows"}
    <div class="window-list-tools">
      <div class="window-picker-row">
        <label class="window-picker-field">
          <span>{isHungarian ? "Elérhető ablakok" : "Available windows"}</span>
          <select bind:value={selectedWindowPath} disabled={windowsLoading || availableWindows.length === 0}>
            {#if availableWindows.length === 0}
              <option value="">
                {windowsLoading
                  ? (isHungarian ? "Ablakok keresése..." : "Finding windows...")
                  : (isHungarian ? "Nem található ablak" : "No visible windows found")}
              </option>
            {:else}
              {#each availableWindows as window}
                <option value={window.executablePath}>
                  {window.title} — {window.executable}
                </option>
              {/each}
            {/if}
          </select>
        </label>
        <Button
          class="list-secondary-button"
          type="button"
          disabled={windowsLoading}
          loading={windowsLoading}
          onclick={() => void refreshAvailableWindows()}
        >
          {isHungarian ? "Frissítés" : "Refresh"}
        </Button>
        <Button
          class="list-add-button"
          type="button"
          disabled={!selectedWindowPath || windowsLoading || selectedWindowAlreadyAllowed}
          onclick={addSelectedWindow}
        >
          {isHungarian ? "Ablak hozzáadása" : "Add window"}
        </Button>
      </div>
      {#if windowsError}
        <p class="window-list-error">{windowsError}</p>
      {/if}

      <div class="window-custom-exe-row">
        <label class="window-picker-field">
          <span>{isHungarian ? "Egyéni EXE fájl" : "Custom executable"}</span>
          <input
            class="window-exe-input"
            bind:value={customExecutable}
            placeholder="app.exe or C:\Program Files\App\app.exe"
            onkeydown={(event) => {
              if (event.key === "Enter") {
                event.preventDefault();
                addCustomExecutable();
              }
            }}
          />
        </label>
        <Button
          class="list-add-button"
          type="button"
          disabled={!customExecutable.trim()}
          onclick={addCustomExecutable}
        >
          {isHungarian ? "EXE hozzáadása" : "Add executable"}
        </Button>
      </div>
      {#if customExecutableError}
        <p class="window-list-error">{customExecutableError}</p>
      {/if}
      <p class="window-list-help">
        {isHungarian
          ? "Az engedélyezés a futó alkalmazás EXE fájlneve vagy teljes elérési útja alapján történik."
          : "Matching uses the running application's executable name or full path."}
      </p>
    </div>
  {:else}
    <Button
      class="list-add-button"
      type="button"
      onclick={() => {
        indexToModify = -1;
        actionMode = "add-item";
      }}
    >
      {$translations.settings.speechRecognition.customWordsAndPhrases.table.button}
    </Button>
  {/if}

  <div class={["data-list-scroll", { "is-disabled": disabled }]}>
    <table class="settings-data-table words-table">
      <thead>
        <tr>
          <th>
            {#if itemName === "customWordsAndPhrases"}
              {$translations.settings.speechRecognition.customWordsAndPhrases.table.title}
            {:else}
              {$translations.settings.windowAllowList.windows.table.title}
            {/if}
          </th>
          <th class="list-actions-heading" aria-label="Actions"></th>
        </tr>
      </thead>
      <tbody>
        {#each items as item, index}
          <tr>
            <td class="list-value-cell" title={item}>
              {itemName === "windows" ? displayExecutable(item) : item}
            </td>
            <td class="list-actions-cell">
              <div class="list-actions">
                <button
                  type="button"
                  class="list-icon-button"
                  aria-label={editLabel}
                  title={editLabel}
                  onclick={() => {
                    indexToModify = index;
                    actionMode = "edit-item";
                  }}
                >
                  <Svg icon="mdiPencil" class="list-action-icon" />
                </button>
                <button
                  type="button"
                  class="list-icon-button danger"
                  aria-label={removeLabel}
                  title={removeLabel}
                  onclick={() => {
                    indexToModify = index;
                    actionMode = "remove-item";
                  }}
                >
                  <Svg icon="mdiTrashCanOutline" class="list-action-icon" />
                </button>
              </div>
            </td>
          </tr>
        {:else}
          <tr>
            <td class="list-empty-cell" colspan="2">{$translations.states.none}</td>
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
</div>

{#if itemName === "customWordsAndPhrases" && actionMode !== "none"}
  <EditItem bind:actionMode bind:itemName bind:indexToModify />
{:else if itemName === "windows" && actionMode !== "none"}
  <EditItem bind:actionMode bind:itemName bind:indexToModify />
{/if}
