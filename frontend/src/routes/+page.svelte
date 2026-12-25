<svelte:options runes={true} />
<script lang="ts">
  import Console from "#components/Console.svelte";
  import Header from "#components/Header.svelte";
  import Layout from "#components/Layout.svelte";
  import TextInput from "#components/TextInput.svelte";
  import config from "#stores/config.js";
  import translations from "#stores/translations.js";
  import { eConsole } from "#stores/console.js";
  import { onMount } from "svelte";
  import { Events } from "@wailsio/runtime";
  import { callDesktop } from "#libs/backend.js";
  import app from "#stores/app.js";
  import { updateStatus } from "#stores/update.js";

  type SpeechEngineStatus = {
    recognitionEngine: string;
    recognitionBackend: string;
    recognitionReady: boolean;
    synthesisEngine: string;
    synthesisEnabled: boolean;
    synthesisReady: boolean;
    synthesisVoice: string;
  };

  let speechStatus = $state<SpeechEngineStatus>({
    recognitionEngine: "whisper.cpp",
    recognitionBackend: "",
    recognitionReady: false,
    synthesisEngine: "Piper (Sherpa-ONNX)",
    synthesisEnabled: false,
    synthesisReady: false,
    synthesisVoice: "",
  });

  onMount(() => {
    const off = Events.On("speech-engines:updated", (event) => {
      speechStatus = event.data as SpeechEngineStatus;
    });
    void callDesktop<SpeechEngineStatus>("GetSpeechEngineStatus")
      .then((status) => (speechStatus = status))
      .catch((error) => console.error("Could not read speech engine status:", error));
    return () => off();
  });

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
        <div class="dictation-detail engine-detail">
          <span>{isHungarian ? "Beszédfelismerés" : "Speech recognition"}</span>
          <strong class="engine-value">
            <span class="engine-name">{speechStatus.recognitionEngine}</span>
            {#if speechStatus.recognitionBackend}
              <span class="engine-voice">{speechStatus.recognitionBackend}</span>
            {/if}
            <span class="engine-state {speechStatus.recognitionReady ? 'ready' : 'not-ready'}">
              <i></i>{speechStatus.recognitionReady
                ? (isHungarian ? "Működik" : "Ready")
                : (isHungarian ? "Nem áll készen" : "Not ready")}
            </span>
          </strong>
        </div>
        <div class="dictation-detail engine-detail">
          <span>{isHungarian ? "Beszédszintézis" : "Speech synthesis"}</span>
          <strong class="engine-value">
            <span class="engine-name">{speechStatus.synthesisEngine}</span>
            {#if speechStatus.synthesisVoice}
              <span class="engine-voice">{speechStatus.synthesisVoice}</span>
            {/if}
            <span class="engine-state {speechStatus.synthesisEnabled ? (speechStatus.synthesisReady ? 'ready' : 'not-ready') : 'disabled'}">
              <i></i>{speechStatus.synthesisEnabled
                ? (speechStatus.synthesisReady
                  ? (isHungarian ? "Kész" : "Ready")
                  : (isHungarian ? "Nem áll készen" : "Not ready"))
                : (isHungarian ? "Letiltva" : "Disabled")}
            </span>
          </strong>
        </div>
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
          <span>{isHungarian ? "Alkalmazásfrissítések" : "Application updates"}</span>
          <strong>{($app.appVersion ? "v" + $app.appVersion : "—")}</strong>
          <span class="update-home-status">
            {$updateStatus.state === "checking"
              ? (isHungarian ? "Frissítések keresése…" : "Checking for updates…")
              : $updateStatus.state === "available"
                ? (isHungarian ? "Frissítés érhető el · v" + $updateStatus.version : "Update available · v" + $updateStatus.version)
                : $updateStatus.state === "up-to-date"
                  ? (isHungarian ? "Naprakész" : "Up to date")
                  : $updateStatus.state === "downloading"
                    ? (isHungarian ? "Frissítés letöltése…" : "Downloading update…")
                    : $updateStatus.state === "ready"
                      ? (isHungarian ? "Frissítés kész · újraindítás…" : "Update ready · restarting…")
                      : $updateStatus.state === "error"
                        ? (isHungarian ? "Frissítésellenőrzés sikertelen" : "Update check failed")
                        : $app.mode === "development"
                          ? (isHungarian ? "Fejlesztői módban nem érhető el" : "Unavailable in development")
                          : (!$config.update.checkOnStartup && !$config.update.autoCheck)
                            ? (isHungarian ? "Még nincs ellenőrizve" : "Not checked")
                            : (isHungarian ? "Ellenőrzésre vár" : "Waiting for check")}
          </span>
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
