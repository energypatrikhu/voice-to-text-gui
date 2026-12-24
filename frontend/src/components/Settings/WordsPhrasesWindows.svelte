<script lang="ts">
  import Button from "$components/Modal/Button.svelte";
  import EditItem from "$components/Settings/EditWordsPhrasesWindows.svelte";
  import Svg from "$components/Svg.svelte";
  import translations from "$stores/translations";
  import type { ConfigOptions } from "$types/ConfigOptions";

  export let items:
    | ConfigOptions["speechRecognition"]["customWordsAndPhrases"]
    | ConfigOptions["windowAllowList"]["windows"];
  export let itemName: "customWordsAndPhrases" | "windows";
  export let disabled = false;
  export let disabledText: string | undefined = undefined;

  let actionMode: "add-item" | "edit-item" | "remove-item" | "none" = "none";
  let indexToModify = -1;

  $: editLabel = itemName === "customWordsAndPhrases"
    ? $translations.settings.speechRecognition.customWordsAndPhrases.modal.titles["edit-item"]
    : $translations.settings.windowAllowList.windows.modal.titles["edit-item"];
  $: removeLabel = itemName === "customWordsAndPhrases"
    ? $translations.settings.speechRecognition.customWordsAndPhrases.modal.titles["remove-item"]
    : $translations.settings.windowAllowList.windows.modal.titles["remove-item"];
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

  <div class="data-list-scroll" class:is-disabled={disabled}>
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
            <td class="list-value-cell">{item}</td>
            <td class="list-actions-cell">
              <div class="list-actions">
                <button
                  type="button"
                  class="list-icon-button"
                  aria-label={editLabel}
                  title={editLabel}
                  disabled={disabled}
                  on:click={() => {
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
                  disabled={disabled}
                  on:click={() => {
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

  <Button
    class="list-add-button"
    type="button"
    disabled={disabled}
    on:click={() => {
      indexToModify = -1;
      actionMode = "add-item";
    }}
  >
    {#if itemName === "customWordsAndPhrases"}
      {$translations.settings.speechRecognition.customWordsAndPhrases.table.button}
    {:else}
      {$translations.settings.windowAllowList.windows.table.button}
    {/if}
  </Button>
</div>

{#if actionMode !== "none"}
  <EditItem bind:actionMode bind:itemName bind:indexToModify />
{/if}
