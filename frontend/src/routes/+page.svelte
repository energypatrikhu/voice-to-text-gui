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
    <section class="home-hero">
      <div class="hero-copy">
        <p class="eyebrow">
          <span class="eyebrow-index">01</span>
          {isHungarian ? "HELYI HANGFELISMERÉS" : "LOCAL SPEECH INPUT"}
        </p>
        <h1 class="hero-title">
          {isHungarian ? "Beszélj." : "Speak."}
          <br />
          <em>{isHungarian ? "A többit intézi." : "We’ll handle the text."}</em>
        </h1>
        <p class="hero-description">
          {isHungarian
            ? "Diktálj bármelyik alkalmazásba. A felismerés a gépeden fut, a szöveg pedig közvetlenül az aktív ablakba kerül."
            : "Dictate into any application. Recognition runs on this device and the finished text goes straight to the active window."}
        </p>
        <div class="hero-state">
          <span class="hero-state-dot" class:offline={!$app.ready}></span>
          <strong>
            {#if $app.ready}
              {isHungarian ? "Készen áll a diktálásra" : "Ready to dictate"}
            {:else}
              {isHungarian ? "Az alkalmazás indul" : "Application is starting"}
            {/if}
          </strong>
          <span class="hero-state-detail">
            {isHungarian ? "Nincs felhő · Nincs feltöltés" : "No cloud · No uploads"}
          </span>
        </div>
      </div>

      <div class="hero-visual" aria-hidden="true">
        <div class="hero-visual-label">
          <span>{isHungarian ? "HANGJEL" : "VOICE SIGNAL"}</span>
          <span>HU / 01</span>
        </div>
        <div class="signal-orbit">
          <div class="signal-orbit-inner">
            <div class="signal-bars">
              <span></span><span></span><span></span><span></span><span></span>
              <span></span><span></span><span></span><span></span><span></span>
              <span></span><span></span><span></span>
            </div>
          </div>
          <span class="orbit-point"></span>
        </div>
        <div class="hero-visual-caption">
          <span>{isHungarian ? "BESZÉD" : "SPEECH"}</span>
          <span class="caption-rule"></span>
          <span>{isHungarian ? "SZÖVEG" : "TEXT"}</span>
        </div>
      </div>
    </section>

    <section class="instrument-strip" aria-label={isHungarian ? "Aktuális beállítások" : "Current configuration"}>
      <div class="instrument-value">
        <span class="instrument-index">A / LANGUAGE</span>
        <strong>Hungarian <small>hu-HU</small></strong>
      </div>
      <div class="instrument-value">
        <span class="instrument-index">B / KEYBOARD OUTPUT</span>
        <strong>{backendLabel}</strong>
      </div>
      <div class="instrument-value">
        <span class="instrument-index">C / ACTIVATION</span>
        <strong class="shortcut-value">{shortcut}</strong>
      </div>
    </section>

    <div class="home-content-grid">
      <section class="activity-panel">
        <div class="section-heading">
          <div>
            <p class="eyebrow"><span class="eyebrow-index">02</span> {isHungarian ? "RENDSZERNAPLÓ" : "SYSTEM FEED"}</p>
            <h2>{isHungarian ? "Aktivitás" : "Activity"}</h2>
          </div>
          <span class="event-count">{String($eConsole.length).padStart(2, "0")} {isHungarian ? "ESEMÉNY" : "EVENTS"}</span>
        </div>
        <Console />
      </section>

      <aside class="workflow-panel">
        <p class="eyebrow"><span class="eyebrow-index">03</span> {isHungarian ? "HASZNÁLAT" : "THE PROCESS"}</p>
        <h2>{isHungarian ? "Három lépés." : "Three steps."}</h2>
        <div class="workflow-list">
          <div class="workflow-item">
            <span class="workflow-number">01</span>
            <div>
              <strong>{isHungarian ? "Aktiválás" : "Activate"}</strong>
              <p>
                {#if $config.input.holdToActivate}
                  {isHungarian ? "Tartsd lenyomva a gyorsbillentyűt." : "Hold your configured shortcut."}
                {:else}
                  {isHungarian ? "Nyomd meg a gyorsbillentyűt." : "Press your configured shortcut."}
                {/if}
              </p>
            </div>
          </div>
          <div class="workflow-item">
            <span class="workflow-number">02</span>
            <div>
              <strong>{isHungarian ? "Diktálás" : "Dictate"}</strong>
              <p>{isHungarian ? "Beszélj természetes tempóban." : "Speak at a natural pace."}</p>
            </div>
          </div>
          <div class="workflow-item">
            <span class="workflow-number">03</span>
            <div>
              <strong>{isHungarian ? "Beillesztés" : "Insert"}</strong>
              <p>{isHungarian ? "A szöveg megjelenik az aktív ablakban." : "Text appears in the active window."}</p>
            </div>
          </div>
        </div>
        <a class="workflow-settings-link" href="/settings">
          {isHungarian ? "Beállítások megnyitása" : "Configure dictation"}
          <span aria-hidden="true">↗</span>
        </a>
      </aside>
    </div>

    <section class="manual-section">
      <div class="manual-heading">
        <p class="eyebrow"><span class="eyebrow-index">04</span> {isHungarian ? "KÉZI BEVITEL" : "MANUAL INPUT"}</p>
        <span>{isHungarian ? "Közvetlen küldés az aktív ablakba" : "Send directly to the focused window"}</span>
      </div>
      <TextInput />
    </section>
  </div>
</Layout>
