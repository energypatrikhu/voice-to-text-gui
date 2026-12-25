<svelte:options runes={true} />
<script lang="ts">
  import Button from "#components/Modal/Button.svelte";
  import Input from "#components/Modal/Input.svelte";
  import translations from "#stores/translations.js";
  import type { GameChatPrefixMapping } from "#types/ConfigOptions.js";

  let { mappings = $bindable() }: { mappings: Array<GameChatPrefixMapping> } = $props();

  function updatePrefix(index: number, event: Event) {
    const prefix = (event.currentTarget as HTMLInputElement).value;
    mappings = mappings.map((mapping, current) =>
      current === index ? { ...mapping, prefix } : mapping,
    );
  }

  function updatePhrases(index: number, event: Event) {
    const value = (event.currentTarget as HTMLInputElement).value;
    const phrases = value.split(",").map((phrase) => phrase.trim()).filter(Boolean);
    mappings = mappings.map((mapping, current) =>
      current === index ? { ...mapping, phrases } : mapping,
    );
  }

  function addMapping() {
    mappings = [...mappings, { prefix: "/", phrases: [] }];
  }

  function removeMapping(index: number) {
    mappings = mappings.filter((_mapping, current) => current !== index);
  }
</script>

<div class="data-list-component">
  <p class="mb-3 text-sm text-neutral-400">
    {$translations.settings.replacers.gameChatPrefixMappings.description}
  </p>
  <div class="data-list-scroll">
    <table class="settings-data-table">
      <thead>
        <tr>
          <th>{$translations.settings.replacers.gameChatPrefixMappings.prefix}</th>
          <th>{$translations.settings.replacers.gameChatPrefixMappings.phrases}</th>
          <th class="list-actions-heading" aria-label="Actions"></th>
        </tr>
      </thead>
      <tbody>
        {#each mappings as mapping, index}
          <tr>
            <td><Input value={mapping.prefix} placeholder="/command" oninput={(event) => updatePrefix(index, event)} /></td>
            <td><Input value={mapping.phrases.join(", ")} placeholder="phrase one, phrase two" oninput={(event) => updatePhrases(index, event)} /></td>
            <td class="list-actions-cell">
              <Button type="button" btnType="cancel" onclick={() => removeMapping(index)}>
                {$translations.settings.replacers.gameChatPrefixMappings.remove}
              </Button>
            </td>
          </tr>
        {:else}
          <tr><td class="list-empty-cell" colspan="3">{$translations.states.none}</td></tr>
        {/each}
      </tbody>
    </table>
  </div>
  <Button type="button" onclick={addMapping}>
    {$translations.settings.replacers.gameChatPrefixMappings.add}
  </Button>
</div>
