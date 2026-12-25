<svelte:options runes={true} />
<script lang="ts">
  import Console from "#components/Console.svelte";
  import Header from "#components/Header.svelte";
  import Layout from "#components/Layout.svelte";
  import TextInput from "#components/TextInput.svelte";
  import config from "#stores/config.js";
  import translations from "#stores/translations.js";
  import { eConsole } from "#stores/console.js";

  let isHungarian = $derived($config.feedback.language === "hu");
  let backendLabel = $derived(
    $config.others.keyboardBackend === "interception"
      ? $translations.settings.others.keyboardBackend.interception
      : $translations.settings.others.keyboardBackend.winapi,
  );
</script>

<Header />

<Layout transition={false}>
  <div class="home-page">
    <section class="dictation-panel">
      <div class="dictation-panel-heading">
        <div>
          <h2>{isHungarian ? "Diktálás" : "Dictation"}</h2>
        </div>
        <div class="shortcut-list" aria-label={isHungarian ? "Gyorsbillentyűk" : "Shortcuts"}>
          {#each $config.input.keyboardShortcuts ?? [] as entry, index}
            <div class="shortcut-item">
              <span class="shortcut-number">{index + 1}</span>
              <div class="shortcut-display">
                {#each entry.shortcut ?? [] as key}
                  <kbd>{key}</kbd>
                {:else}
                  <span>—</span>
                {/each}
              </div>
            </div>
          {:else}
            <span class="shortcut-empty">—</span>
          {/each}
        </div>
      </div>

      <div class="dictation-details">
        <div class="dictation-detail">
          <span>{isHungarian ? "Billentyűzetes bevitel" : "Keyboard output"}</span>
          <strong>{backendLabel}</strong>
        </div>
        <div class="dictation-detail">
          <span>{isHungarian ? "Ablakengedélylista állapota" : "Window whitelist status"}</span>
          <strong>
            {$config.windowAllowList.enabled
              ? (isHungarian ? "Engedélyezve · " + $config.windowAllowList.windows.length + " ablak" : "Enabled · " + $config.windowAllowList.windows.length + " windows")
              : (isHungarian ? "Letiltva" : "Disabled")}
          </strong>
        </div>
        <div class="dictation-detail">
          <span>{isHungarian ? "Működés" : "Mode"}</span>
          <strong>{$config.input.holdToActivate
            ? (isHungarian ? "Nyomva tartás" : "Hold to dictate")
            : (isHungarian ? "Kapcsoló mód" : "Toggle mode")}</strong>
        </div>
      </div>
    </section>

    <section class="panel activity-panel">
      <div class="panel-heading">
        <h2>{isHungarian ? "Aktivitás" : "Activity"}</h2>
        <span class="panel-count">{String($eConsole.length)} {isHungarian ? "esemény" : "events"}</span>
      </div>
      <Console />
    </section>

    <section class="panel manual-input-panel">
      <div class="panel-heading">
        <h2>{isHungarian ? "Kézi szövegbevitel" : "Manual text input"}</h2>
      </div>
      <TextInput />
    </section>
  </div>
</Layout>
