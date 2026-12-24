<script lang="ts">
  import Button from "$components/Modal/Button.svelte";
  import Input from "$components/Modal/Input.svelte";
  import Modal from "$components/Modal/Modal.svelte";
  import Option from "$components/Modal/Option.svelte";
  import Select from "$components/Modal/Select.svelte";
  import { shortcutKeys } from "$libs/shortcutKeys";
  import config from "$stores/config";
  import translations from "$stores/translations";

  export let actionMode:
    | "add-shortcut"
    | "edit-shortcut"
    | "remove-shortcut"
    | "none";
  export let indexToModify: number;

  let buttons: Array<string> =
    indexToModify !== -1 ?
      [...$config.input.keyboardShortcuts[indexToModify].shortcut]
    : [shortcutKeys[0]];

  let outputPrefix =
    indexToModify !== -1 ?
      $config.input.keyboardShortcuts[indexToModify].outputPrefix
    : "";

  $: title =
    actionMode !== "none" ?
      (
        actionMode in
        $translations.settings.input.keyboardShortcuts.modal.titles
      ) ?
        $translations.settings.input.keyboardShortcuts.modal.titles[actionMode]
      : ""
    : "";
  function saveShortcut() {
    const shortcut = {
      outputPrefix: outputPrefix !== "" ? outputPrefix : null,
      shortcut: [...buttons],
    };

    config.update((current) => {
      const currentShortcuts = current.input.keyboardShortcuts;
      let keyboardShortcuts = currentShortcuts;

      if (actionMode === "add-shortcut") {
        if (buttons.length > 0) {
          keyboardShortcuts = [...currentShortcuts, shortcut];
        }
      } else if (actionMode === "edit-shortcut") {
        keyboardShortcuts = currentShortcuts.map((entry, index) =>
          index === indexToModify ? shortcut : entry,
        );
      }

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

</script>

<!-- svelte-ignore a11y-click-events-have-key-events -->
<!-- svelte-ignore a11y-no-static-element-interactions -->
<div
  on:click|self="{() => (actionMode = 'none')}"
  class="w-full h-[calc(100%-48px)] top-12 left-0 flex items-center justify-center fixed bg-black/25 backdrop-blur"
>
  <Modal header="{title}">
    {#if actionMode === "remove-shortcut"}
      <span>{$translations.settings.input.keyboardShortcuts.modal.prefix}:</span
      >
      <Input
        placeholder="{$translations.states.none}"
        bind:value="{outputPrefix}"
        disabled
      />

      <span
        >{$translations.settings.input.keyboardShortcuts.modal.shortcut}:</span
      >
      <div class="flex flex-col gap-0">
        {#each buttons as _button, index}
          <Select
            bind:value="{buttons[index]}"
            disabled
          >
            {#each shortcutKeys as key}
              <Option value="{key}">{key}</Option>
            {/each}
          </Select>
        {/each}
      </div>
    {:else}
      <span>{$translations.settings.input.keyboardShortcuts.modal.prefix}:</span
      >
      <Input
        placeholder="{$translations.states.none}"
        bind:value="{outputPrefix}"
      />

      <span
        >{$translations.settings.input.keyboardShortcuts.modal.shortcut}{(
          buttons.length > 1
        ) ?
          " (Combo)"
        : ""}:</span
      >
      <div class="flex flex-col gap-0">
        {#each buttons as _button, index}
          <Select
            bind:value="{buttons[index]}"
            required
          >
            {#each shortcutKeys as key}
              <Option value="{key}">{key}</Option>
            {/each}
          </Select>
        {/each}
      </div>

      <div class="flex gap-4">
        <Button
          type="button"
          disabled="{buttons.length > 3}"
          on:click="{function () {
            if (buttons.length < 4) buttons = [...buttons, shortcutKeys[0]];
          }}"
        >
          {$translations.settings.input.keyboardShortcuts.modal.buttons[
            "add-button"
          ]}
        </Button>

        <Button
          type="button"
          btnType="cancel"
          disabled="{buttons.length < 2}"
          on:click="{function () {
            if (buttons.length > 1) buttons = buttons.slice(0, -1);
          }}"
        >
          {$translations.settings.input.keyboardShortcuts.modal.buttons[
            "remove-button"
          ]}
        </Button>
      </div>
    {/if}

    <div class="flex justify-around w-full">
      {#if actionMode !== "remove-shortcut"}
        <Button type="button" on:click="{saveShortcut}">
          {$translations.buttons.save}
        </Button>
      {:else}
        <Button type="button" on:click="{removeShortcut}">
          {$translations.buttons.remove}
        </Button>
      {/if}

      <Button
        type="button"
        btnType="cancel"
        on:click="{() => (actionMode = 'none')}"
      >
        {$translations.buttons.cancel}
      </Button>
    </div>
  </Modal>
</div>
