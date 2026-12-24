<script lang="ts">
  import { Events } from "@wailsio/runtime";
  import { onMount } from "svelte";
  import { fade } from "svelte/transition";
  import Loading from "$components/Loading.svelte";
  import Console from "$components/Console.svelte";
  import app from "$stores/app";
  import config from "$stores/config";
  import macros from "$stores/macros";
  import translations from "$stores/translations";
  import { callDesktop, invokeDesktop } from "$libs/backend";
  import { updateConsoleStore } from "$stores/console";
  import type { BootstrapData } from "$types/BootstrapData";
  import type { KeyboardBackendStatus, NativeRuntimeUpdateStatus } from "$types/App";
  import type { ConfigOptions } from "$types/ConfigOptions";
  import type { Translations } from "$types/Translations";
  import "../app.css";

  let ready = false;
  let initializing = true;
  let initializationError = "";

  onMount(() => {
    window.audioPlayback = new Audio();

    const blockMouseHistoryNavigation = (mouseEvent: MouseEvent) => {
      if (mouseEvent.button !== 3 && mouseEvent.button !== 4) return;
      mouseEvent.preventDefault();
      mouseEvent.stopImmediatePropagation();
    };

    const blockKeyboardHistoryNavigation = (keyboardEvent: KeyboardEvent) => {
      const key = keyboardEvent.key.toLowerCase();
      const isHistoryShortcut =
        (keyboardEvent.altKey && (key === "arrowleft" || key === "arrowright")) ||
        key === "browserback" ||
        key === "browserforward";

      if (!isHistoryShortcut) return;
      keyboardEvent.preventDefault();
      keyboardEvent.stopImmediatePropagation();
    };

    // Block browser history navigation before the WebView can act on it.
    window.addEventListener("pointerdown", blockMouseHistoryNavigation, true);
    window.addEventListener("mousedown", blockMouseHistoryNavigation, true);
    window.addEventListener("mouseup", blockMouseHistoryNavigation, true);
    window.addEventListener("auxclick", blockMouseHistoryNavigation, true);
    window.addEventListener("keydown", blockKeyboardHistoryNavigation, true);

    Events.On("app:log", (event) => {
      const entry = event.data as Record<string, unknown>;
      updateConsoleStore(entry);
      if ($config.logs?.saveToFile) {
        invokeDesktop("AppendLog", {
          ...entry,
          filename: $app.startupDate + ".log",
        });
      }
    });

    Events.On("config:updated", (event) => {
      $config = event.data as ConfigOptions;
    });

    Events.On("translations:updated", (event) => {
      $translations = event.data as Translations;
    });

    Events.On("keyboard-backends:updated", (event) => {
      $app.keyboardBackendStatus = event.data as KeyboardBackendStatus;
    });

    Events.On("native-runtime:updates", (event) => {
      $app.nativeRuntimeUpdates = event.data as NativeRuntimeUpdateStatus;
    });

    Events.On("audio:selected", (event) => {
      const selected = event.data as ConfigOptions["feedback"]["sounds"]["file"];
      if (selected) {
        $config.feedback.sounds.file = selected;
      }
    });

    Events.On("audio:play", (event) => {
      const playback = event.data as { src?: string; volume?: number };
      if (!playback.src || playback.volume === undefined) return;

      const source = String(playback.src);
      window.audioPlayback.src =
        source.startsWith("/") || /^(https?:|data:|blob:)/i.test(source)
          ? source
          : `/__local_audio?path=${encodeURIComponent(source)}`;
      window.audioPlayback.volume = playback.volume;
      void window.audioPlayback.play().catch(console.error);
    });

    void initialize();
  });

  async function initialize() {
    initializing = true;
    initializationError = "";

    try {
      const data = await callDesktop<BootstrapData>("Initialize");
      $config = data.config;
      $macros = data.macros;
      $translations = data.translations;
      $app = {
        appVersion: data.appVersion,
        wailsVersion: data.wailsVersion,
        startupDate: data.startupDate,
        mode: data.mode,
        keyboardBackendStatus: data.keyboardBackendStatus,
        nativeRuntimeUpdates: $app.nativeRuntimeUpdates ?? data.nativeRuntimeUpdates,
        ready: true,
      };
      ready = true;
    } catch (error) {
      initializationError = error instanceof Error ? error.message : String(error);
      updateConsoleStore({
        severity: "Error",
        type: "Normal",
        lang: "txt",
        textArray: ["Startup failed: " + initializationError],
      });
      console.error("Could not initialize the desktop backend:", error);
    } finally {
      initializing = false;
    }
  }
</script>

{#if ready}
  <div class="ready-screen" in:fade={{ duration: 300 }}>
    <slot />
  </div>
{:else}
  <main class="startup-screen" out:fade={{ duration: 260 }}>
    <header class="startup-header">
      <div class="startup-brand">
        <span class="brand-icon" aria-hidden="true">V</span>
        <strong>Voice to Text</strong>
      </div>
      <span class="startup-not-ready" class:failed={!initializing}>
        <span class="startup-status-dot"></span>
        {initializing ? "Loading · Not ready" : "Not ready"}
      </span>
    </header>

    <section class="startup-state">
      {#if initializing}
        <Loading class="startup-spinner" />
      {:else}
        <span class="startup-error-icon" aria-hidden="true">!</span>
      {/if}
      <div class="startup-state-copy">
        <h1>{initializing ? "Preparing the speech engine" : "Initialization failed"}</h1>
        <p>
          {initializing
            ? "Loading and warming up the offline speech recognition and speech output components. The app will open when everything is ready."
            : "The app is not ready. Review the startup log and retry initialization."}
        </p>
        {#if !initializing}
          <button class="startup-retry" type="button" on:click={() => void initialize()}>
            Retry initialization
          </button>
        {/if}
        {#if $app.nativeRuntimeUpdates?.updateAvailable}
          <p class="startup-runtime-update">
            Native runtime update available:
            {#if $app.nativeRuntimeUpdates.whisper.updateAvailable}
              Whisper {$app.nativeRuntimeUpdates.whisper.installedVersion} → {$app.nativeRuntimeUpdates.whisper.latestVersion}
            {/if}
            {#if $app.nativeRuntimeUpdates.interception.updateAvailable}
              Interception {$app.nativeRuntimeUpdates.interception.installedVersion} → {$app.nativeRuntimeUpdates.interception.latestVersion}
            {/if}
            . Runtime files remain pinned until deliberately updated and rebuilt.
          </p>
        {:else if $app.nativeRuntimeUpdates?.error}
          <p class="startup-runtime-update">
            Could not check native runtime updates: {$app.nativeRuntimeUpdates.error}
          </p>
        {/if}
      </div>
    </section>

    <section class="startup-console-panel" aria-label="Startup console">
      <div class="startup-console-heading">
        <h2>Console</h2>
        <span>{initializing ? "INITIALIZING" : "STARTUP LOG"}</span>
      </div>
      <Console />
    </section>
  </main>
{/if}
