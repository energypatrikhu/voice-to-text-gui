<svelte:options runes={true} />
<script lang="ts">
  import Button from "#components/Modal/Button.svelte";
  import Input from "#components/Modal/Input.svelte";
  import Modal from "#components/Modal/Modal.svelte";
  import config from "#stores/config.js";
  import translations from "#stores/translations.js";
  import Textarea from "../Modal/Textarea.svelte";

  let {
    actionMode = $bindable(),
    itemName = $bindable(),
    indexToModify = $bindable(),
  }: {
    actionMode: "add-item" | "edit-item" | "remove-item" | "none";
    itemName: "customWordsAndPhrases" | "windows";
    indexToModify: number;
  } = $props();

  let value = $state(
    indexToModify !== -1
      ? itemName === "customWordsAndPhrases"
        ? $config.speechRecognition.customWordsAndPhrases[indexToModify] ?? ""
        : $config.windowAllowList.windows[indexToModify] ?? ""
      : "",
  );

  let title = $derived(
    actionMode !== "none"
      ? itemName === "customWordsAndPhrases"
        ? $translations.settings.speechRecognition.customWordsAndPhrases.modal.titles[actionMode]
        : $translations.settings.windowAllowList.windows.modal.titles[actionMode]
      : "",
  );

  let fieldLabel = $derived(
    itemName === "customWordsAndPhrases"
      ? $translations.settings.speechRecognition.customWordsAndPhrases.modal.wordPhrase
      : $translations.settings.windowAllowList.windows.modal.windowName,
  );

  function saveItem() {
    const nextValue = value.trim();
    if (!nextValue) return;

    config.update((current) => {
      if (itemName === "customWordsAndPhrases") {
        const currentItems = current.speechRecognition.customWordsAndPhrases;
        const nextItems = [...currentItems];
        if (actionMode === "add-item") nextItems.push(nextValue);
        else if (actionMode === "edit-item" && indexToModify >= 0 && indexToModify < nextItems.length) {
          nextItems[indexToModify] = nextValue;
        }
        return {
          ...current,
          speechRecognition: {
            ...current.speechRecognition,
            customWordsAndPhrases: nextItems,
          },
        };
      }

      const currentItems = current.windowAllowList.windows;
      const nextItems = [...currentItems];
      if (actionMode === "add-item") nextItems.push(nextValue);
      else if (actionMode === "edit-item" && indexToModify >= 0 && indexToModify < nextItems.length) {
        nextItems[indexToModify] = nextValue;
      }
      return {
        ...current,
        windowAllowList: {
          ...current.windowAllowList,
          windows: nextItems,
        },
      };
    });

    actionMode = "none";
  }

  function removeItem() {
    config.update((current) => {
      if (itemName === "customWordsAndPhrases") {
        return {
          ...current,
          speechRecognition: {
            ...current.speechRecognition,
            customWordsAndPhrases: current.speechRecognition.customWordsAndPhrases.filter(
              (_item, index) => index !== indexToModify,
            ),
          },
        };
      }

      return {
        ...current,
        windowAllowList: {
          ...current.windowAllowList,
          windows: current.windowAllowList.windows.filter(
            (_item, index) => index !== indexToModify,
          ),
        },
      };
    });
    actionMode = "none";
  }

  function dismissOverlay(event: MouseEvent) {
    if (event.target !== event.currentTarget) return;
    actionMode = "none";
  }
</script>

<!-- svelte-ignore a11y-click-events-have-key-events -->
<!-- svelte-ignore a11y-no-static-element-interactions -->
<div class="modal-overlay" onclick={dismissOverlay}>
  <Modal header={title}>
    <label class="modal-field">
      <span>{fieldLabel}</span>
      {#if itemName === "customWordsAndPhrases"}
        <Textarea
          placeholder={fieldLabel}
          bind:value
          disabled={actionMode === "remove-item"}
          required
        />
      {:else}
        <Input
          placeholder={fieldLabel}
          bind:value
          disabled={actionMode === "remove-item"}
          required
        />
      {/if}
    </label>

    <div class="modal-actions">
      {#if actionMode === "remove-item"}
        <Button type="button" onclick={removeItem}>
          {$translations.buttons.remove}
        </Button>
      {:else}
        <Button type="button" disabled={!value.trim()} onclick={saveItem}>
          {$translations.buttons.save}
        </Button>
      {/if}
      <Button type="button" btnType="cancel" onclick={() => (actionMode = "none")}>
        {$translations.buttons.cancel}
      </Button>
    </div>
  </Modal>
</div>
