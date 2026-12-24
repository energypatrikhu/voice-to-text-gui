<script lang="ts">
  import Console from "$components/Console.svelte";
  import Header from "$components/Header.svelte";
  import Layout from "$components/Layout.svelte";
  import TextInput from "$components/TextInput.svelte";
  import app from "$stores/app";
  import config from "$stores/config";
  import translations from "$stores/translations";
  import { eConsole } from "$stores/console";

  $: isHungarian = $config.feedback.language === "hu";
  $: shortcut = $config.input.keyboardShortcuts?.[0]?.shortcut?.join(" + ") ?? "—";
  $: backendLabel = $config.others.keyboardBackend === "interception"
    ? $translations.settings.others.keyboardBackend.interception
    : $translations.settings.others.keyboardBackend.winapi;
</script>

<Header />

<Layout transition={false}>
  <div class="home-page">
    <header class="page-heading">
      <div>
        <h1 class="page-title">{isHungarian ? "Voice to Text" : "Voice to Text"}</h1>
        <p class="page-description">
          {isHungarian
            ? "Offline beszédfelismerés és közvetlen szövegbevitel bármelyik alkalmazásba."
            : "Offline speech recognition with direct text input into any application."}
        </p>
      </div>
      <div class="app-status">
        <span class="status-dot" class:starting={!$app.ready}></span>
        {$app.ready
          ? (isHungarian ? "Készen áll" : "Ready")
          : (isHungarian ? "Indítás..." : "Starting")}
      </div>
    </header>

    <section class="dictation-panel">
      <div class="dictation-panel-heading">
        <div>
          <h2>{isHungarian ? "Diktálás" : "Dictation"}</h2>
          <p class="panel-description">
            {$config.input.holdToActivate
              ? (isHungarian ? "Tartsd lenyomva a gyorsbillentyűt a beszéd rögzítéséhez." : "Hold the shortcut to record speech.")
              : (isHungarian ? "Nyomd meg a gyorsbillentyűt a diktálás indításához." : "Press the shortcut to start dictation.")}
          </p>
        </div>
        <div class="shortcut-display" aria-label={isHungarian ? "Aktiváló gyorsbillentyű" : "Activation shortcut"}>
          {#each shortcut.split(" + ") as key}
            <kbd>{key}</kbd>
          {/each}
        </div>
      </div>

      <div class="dictation-details">
        <div class="dictation-detail">
          <span>{isHungarian ? "Felismerési nyelv" : "Recognition language"}</span>
          <strong>Hungarian (hu-HU)</strong>
        </div>
        <div class="dictation-detail">
          <span>{isHungarian ? "Billentyűzetes bevitel" : "Keyboard output"}</span>
          <strong>{backendLabel}</strong>
        </div>
        <div class="dictation-detail">
          <span>{isHungarian ? "Működés" : "Mode"}</span>
          <strong>{$config.input.holdToActivate
            ? (isHungarian ? "Nyomva tartás" : "Hold to dictate")
            : (isHungarian ? "Kapcsoló mód" : "Toggle mode")}</strong>
        </div>
      </div>
    </section>

    <div class="home-grid">
      <section class="panel">
        <div class="panel-heading">
          <h2>{isHungarian ? "Aktivitás" : "Activity"}</h2>
          <span class="panel-count">{String($eConsole.length)} {isHungarian ? "esemény" : "events"}</span>
        </div>
        <Console />
      </section>

      <section class="panel">
        <div class="panel-heading">
          <h2>{isHungarian ? "Kézi szövegbevitel" : "Manual text input"}</h2>
        </div>
        <TextInput />
      </section>
    </div>
  </div>
</Layout>
