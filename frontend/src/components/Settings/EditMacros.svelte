<script lang="ts">
  import Button from "#components/Modal/Button.svelte";
  import Input from "#components/Modal/Input.svelte";
  import Modal from "#components/Modal/Modal.svelte";
  import Textarea from "#components/Modal/Textarea.svelte";
  import macros from "#stores/macros.js";
  import translations from "#stores/translations.js";

  export let actionMode: "add-macro" | "edit-macro" | "remove-macro" | "none";
  export let indexToModify: number;

  let { handler, prefix, text } =
    indexToModify !== -1
      ? { ...$macros[indexToModify] }
      : { handler: "", prefix: "", text: "" };

  $: title =
    actionMode !== "none"
      ? $translations.settings.macros.macros.modal.titles[actionMode]
      : "";

  function saveMacro() {
    if (!handler.trim() || !text.trim()) return;

    const nextMacro = {
      handler: handler.trim(),
      prefix: prefix.trim(),
      text,
    };

    macros.update((current) => {
      if (actionMode === "add-macro") return [...current, nextMacro];
      if (actionMode === "edit-macro") {
        return current.map((macro, index) => index === indexToModify ? nextMacro : macro);
      }
      return current;
    });
    actionMode = "none";
  }

  function removeMacro() {
    macros.update((current) =>
      current.filter((_macro, index) => index !== indexToModify),
    );
    actionMode = "none";
  }
</script>

<!-- svelte-ignore a11y-click-events-have-key-events -->
<!-- svelte-ignore a11y-no-static-element-interactions -->
<div class="modal-overlay" on:click|self={() => (actionMode = "none")}>
  <Modal header={title}>
    <label class="modal-field">
      <span>{$translations.settings.macros.macros.modal.handler}</span>
      <Input
        placeholder={$translations.settings.macros.macros.modal.handler}
        bind:value={handler}
        disabled={actionMode === "remove-macro"}
        required
      />
    </label>

    <label class="modal-field">
      <span>{$translations.settings.macros.macros.modal.prefix}</span>
      <Input
        placeholder={$translations.states.none}
        bind:value={prefix}
        disabled={actionMode === "remove-macro"}
      />
    </label>

    <label class="modal-field">
      <span>{$translations.settings.macros.macros.modal.text}</span>
      <Textarea
        placeholder={$translations.settings.macros.macros.modal.text}
        bind:value={text}
        disabled={actionMode === "remove-macro"}
        rows={4}
        required
      />
    </label>

    <div class="modal-actions">
      {#if actionMode === "remove-macro"}
        <Button type="button" on:click={removeMacro}>
          {$translations.buttons.remove}
        </Button>
      {:else}
        <Button type="button" disabled={!handler.trim() || !text.trim()} on:click={saveMacro}>
          {$translations.buttons.save}
        </Button>
      {/if}
      <Button type="button" btnType="cancel" on:click={() => (actionMode = "none")}>
        {$translations.buttons.cancel}
      </Button>
    </div>
  </Modal>
</div>
