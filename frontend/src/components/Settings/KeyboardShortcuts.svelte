<script lang="ts">
  import Button from "#components/Modal/Button.svelte";
  import EditShortcut from "#components/Settings/EditShortcut.svelte";
  import Svg from "#components/Svg.svelte";
  import translations from "#stores/translations.js";
  import type { ConfigOptions } from "#types/ConfigOptions.js";

  export let keyboardShortcuts: ConfigOptions["input"]["keyboardShortcuts"];

  let actionMode:
    | "add-shortcut"
    | "edit-shortcut"
    | "remove-shortcut"
    | "none" = "none";
  let indexToModify = -1;
</script>

<div class="data-list-component">
  <div class="data-list-scroll">
    <table class="settings-data-table shortcuts-table">
      <thead>
        <tr>
          <th>{$translations.settings.input.keyboardShortcuts.table.prefix}</th>
          <th>{$translations.settings.input.keyboardShortcuts.table.shortcut}</th>
          <th class="list-actions-heading" aria-label="Actions"></th>
        </tr>
      </thead>
      <tbody>
        {#each keyboardShortcuts as { outputPrefix, shortcut }, index}
          <tr>
            <td class="list-muted-cell">
              {outputPrefix || $translations.states.none}
            </td>
            <td>
              <div class="key-sequence">
                {#each shortcut as key, keyIndex}
                  {#if keyIndex > 0}<span class="key-separator">+</span>{/if}
                  <kbd>{key}</kbd>
                {/each}
              </div>
            </td>
            <td class="list-actions-cell">
              <div class="list-actions">
                <button
                  type="button"
                  class="list-icon-button"
                  aria-label="Edit shortcut"
                  title="Edit shortcut"
                  on:click={() => {
                    indexToModify = index;
                    actionMode = "edit-shortcut";
                  }}
                >
                  <Svg icon="mdiPencil" class="list-action-icon" />
                </button>
                <button
                  type="button"
                  class="list-icon-button danger"
                  aria-label="Remove shortcut"
                  title="Remove shortcut"
                  on:click={() => {
                    indexToModify = index;
                    actionMode = "remove-shortcut";
                  }}
                >
                  <Svg icon="mdiTrashCanOutline" class="list-action-icon" />
                </button>
              </div>
            </td>
          </tr>
        {:else}
          <tr>
            <td class="list-empty-cell" colspan="3">{$translations.states.none}</td>
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
  <Button
    class="list-add-button"
    type="button"
    on:click={() => {
      indexToModify = -1;
      actionMode = "add-shortcut";
    }}
  >
    {$translations.settings.input.keyboardShortcuts.table.button}
  </Button>
</div>

{#if actionMode !== "none"}
  <EditShortcut bind:actionMode bind:indexToModify />
{/if}
