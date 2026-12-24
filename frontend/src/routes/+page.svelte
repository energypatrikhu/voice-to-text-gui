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
    <div class="page-intro">
      <div>
        <p class="page-eyebrow">{isHungarian ? "HANGMUNKAFOLYAMAT" : "VOICE WORKSPACE"}</p>
        <h1 class="page-title">{isHungarian ? "Munkaterület" : "Workspace"}</h1>
        <p class="page-description">
          {isHungarian
            ? "Beszélj természetesen. A felismert szöveg közvetlenül az aktív alkalmazásba kerül."
            : "Speak naturally. Recognized text is delivered directly to the application you're working in."}
        </p>
      </div>
      <div class="status-pill">
        <span class="processing-dot"></span>
        {#if $app.ready}
          {isHungarian ? "Alkalmazás kész" : "Application ready"}
        {:else}
          {isHungarian ? "Indítás…" : "Starting…"}
        {/if}
      </div>
    </div>

    <div class="overview-grid">
      <article class="overview-card">
        <div class="overview-icon" aria-hidden="true">文</div>
        <div class="overview-copy">
          <span>{isHungarian ? "Felismerési nyelv" : "Recognition language"}</span>
          <strong>Hungarian · hu-HU</strong>
        </div>
      </article>
      <article class="overview-card">
        <div class="overview-icon" aria-hidden="true">⌨</div>
        <div class="overview-copy">
          <span>{isHungarian ? "Billentyűzet-kimenet" : "Keyboard output"}</span>
          <strong>{backendLabel}</strong>
        </div>
      </article>
      <article class="overview-card">
        <div class="overview-icon" aria-hidden="true">⌘</div>
        <div class="overview-copy">
          <span>{isHungarian ? "Aktiválási gyorsbillentyű" : "Activation shortcut"}</span>
          <strong>{shortcut}</strong>
        </div>
      </article>
    </div>

    <div class="workspace-grid">
      <div class="workspace-main-column">
        <section class="surface-card activity-panel">
          <div class="panel-heading">
            <div>
              <h2>{isHungarian ? "Legutóbbi aktivitás" : "Recent activity"}</h2>
              <p>{isHungarian ? "Felismerési és rendszerüzenetek" : "Recognition events and system messages"}</p>
            </div>
            <span class="panel-count">{isHungarian ? "ESEMÉNYEK" : "EVENTS"} · {$eConsole.length}</span>
          </div>
          <Console />
        </section>

        <TextInput />
      </div>

      <aside class="surface-card workflow-panel">
        <h2>{isHungarian ? "Gyors útmutató" : "Quick guide"}</h2>
        <p>
          {isHungarian
            ? "A hangból szöveg néhány egyszerű lépésben."
            : "Turn speech into text in a few simple steps."}
        </p>
        <div class="workflow-item">
          <span class="workflow-item-mark">01</span>
          <div>
            <strong>{isHungarian ? "Aktiválás" : "Activate"}</strong>
            <span>
              {#if $config.input.holdToActivate}
                {isHungarian
                  ? "Tartsd lenyomva a gyorsbillentyűt beszéd közben."
                  : "Hold your configured shortcut while speaking."}
              {:else}
                {isHungarian
                  ? "Nyomd meg a gyorsbillentyűt a rögzítés indításához."
                  : "Press your shortcut to start capturing speech."}
              {/if}
            </span>
          </div>
        </div>
        <div class="workflow-item">
          <span class="workflow-item-mark">02</span>
          <div>
            <strong>{isHungarian ? "Beszéd" : "Speak"}</strong>
            <span>
              {isHungarian
                ? "Beszélj természetes tempóban, a felismerés helyben fut."
                : "Speak at a natural pace; recognition runs locally."}
            </span>
          </div>
        </div>
        <div class="workflow-item">
          <span class="workflow-item-mark">03</span>
          <div>
            <strong>{isHungarian ? "Beillesztés" : "Insert"}</strong>
            <span>
              {isHungarian
                ? "A felismert szöveg az aktív ablakba kerül."
                : "The recognized text is sent to the active window."}
            </span>
          </div>
        </div>
        <a class="workflow-settings-link" href="/settings">
          <span>{isHungarian ? "Beállítások testreszabása" : "Customize settings"}</span>
          <span aria-hidden="true">→</span>
        </a>
      </aside>
    </div>
  </div>
</Layout>
