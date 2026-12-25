<svelte:options runes={true} />
<script lang="ts">
  import Button from "#components/Modal/Button.svelte";
  import EditMacros from "#components/Settings/EditMacros.svelte";
  import Svg from "#components/Svg.svelte";
  import translations from "#stores/translations.js";
  import type { Macro } from "#types/Macro.js";

  let { macros = $bindable() }: { macros: Array<Macro> } = $props();

  let actionMode = $state<"add-macro" | "edit-macro" | "remove-macro" | "none">("none");
  let indexToModify = $state(-1);
</script>

<div class="data-list-component">
  <div class="data-list-scroll">
    <table class="settings-data-table macros-table">
      <thead>
        <tr>
          <th>{$translations.settings.macros.macros.modal.handler}</th>
          <th>{$translations.settings.macros.macros.modal.prefix}</th>
          <th>{$translations.settings.macros.macros.modal.text}</th>
          <th class="list-actions-heading" aria-label="Actions"></th>
        </tr>
      </thead>
      <tbody>
        {#each macros as { handler, prefix, text }, index}
          <tr>
            <td class="macro-handler">{handler}</td>
            <td class="list-muted-cell">
              {prefix || $translations.states.none}
            </td>
            <td>
              <span class="macro-text-preview" title={text}>{text}</span>
            </td>
            <td class="list-actions-cell">
              <div class="list-actions">
                <button
                  type="button"
                  class="list-icon-button"
                  aria-label="Edit macro"
                  title="Edit macro"
                  onclick={() => {
                    indexToModify = index;
                    actionMode = "edit-macro";
                  }}
                >
                  <Svg icon="mdiPencil" class="list-action-icon" />
                </button>
                <button
                  type="button"
                  class="list-icon-button danger"
                  aria-label="Remove macro"
                  title="Remove macro"
                  onclick={() => {
                    indexToModify = index;
                    actionMode = "remove-macro";
                  }}
                >
                  <Svg icon="mdiTrashCanOutline" class="list-action-icon" />
                </button>
              </div>
            </td>
          </tr>
        {:else}
          <tr>
            <td class="list-empty-cell" colspan="4">{$translations.states.none}</td>
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
  <Button
    class="list-add-button"
    type="button"
    onclick={() => {
      indexToModify = -1;
      actionMode = "add-macro";
    }}
  >
    {$translations.settings.macros.macros.table.button}
  </Button>
</div>

{#if actionMode !== "none"}
  <EditMacros bind:actionMode bind:indexToModify />
{/if}
