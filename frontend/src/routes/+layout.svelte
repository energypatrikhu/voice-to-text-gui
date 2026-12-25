<svelte:options runes={true} />
<script lang="ts">
  import type { Snippet } from "svelte";
  import { Events } from "@wailsio/runtime";
  import { onMount } from "svelte";
  import { fade } from "svelte/transition";
  import Loading from "#components/Loading.svelte";
  import Console from "#components/Console.svelte";
  import app from "#stores/app.js";
  import config from "#stores/config.js";
  import macros from "#stores/macros.js";
  import translations from "#stores/translations.js";
  import { callDesktop, invokeDesktop } from "#libs/backend.js";
  import { updateConsoleStore } from "#stores/console.js";
  import type { BootstrapData } from "#types/BootstrapData.js";
  import type { KeyboardBackendStatus } from "#types/App.js";
  import type { ConfigOptions } from "#types/ConfigOptions.js";
  import type { Translations } from "#types/Translations.js";
  import { updateStatus } from "#stores/update.js";
  import "../app.css";

  let { children }: { children: Snippet } = $props();

  let ready = $state(false);
  let initializing = $state(true);
  let initializationError = $state("");
  let updateProgress = $state({
    stage: "",
    version: "",
    written: 0,
    total: 0,
    error: "",
  });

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
    window.addEventListener("pointerup", blockMouseHistoryNavigation, true);
    window.addEventListener("auxclick", blockMouseHistoryNavigation, true);
    window.addEventListener("keydown", blockKeyboardHistoryNavigation, true);
    window.addEventListener("contextmenu", (event) => {
      event.preventDefault();
      event.stopImmediatePropagation();
    }, true);

    Events.On("app:update-status", (event) => {
      const status = event.data as {
        state?: string;
        version?: string;
        error?: string;
        written?: number;
        total?: number;
      };
      const written = status.written ?? 0;
      const total = status.total ?? 0;
      $updateStatus = {
        ...$updateStatus,
        state: (status.state as typeof $updateStatus.state) ?? "idle",
        version: status.version ?? "",
        error: status.error ?? "",
        written,
        total,
      };
      updateProgress = {
        stage: status.state ?? "",
        version: status.version ?? "",
        written,
        total,
        error: status.error ?? "",
      };
    });

    Events.On("wails:updater:check-started", () => {
      $updateStatus = { ...$updateStatus, state: "checking", error: "" };
      updateProgress = { stage: "checking", version: "", written: 0, total: 0, error: "" };
    });
    Events.On("wails:updater:update-available", (event) => {
      const release = event.data as { version?: string };
      updateProgress = { stage: "available", version: release.version ?? "", written: 0, total: 0, error: "" };
    });
    Events.On("wails:updater:download-started", () => {
      updateProgress = { ...updateProgress, stage: "downloading" };
    });
    Events.On("wails:updater:download-progress", (event) => {
      const progress = event.data as { written?: number; total?: number };
      updateProgress = { ...updateProgress, stage: "downloading", written: progress.written ?? 0, total: progress.total ?? 0 };
      $updateStatus = { ...$updateStatus, state: "downloading", written: progress.written ?? 0, total: progress.total ?? 0 };
    });
    Events.On("wails:updater:verifying", () => {
      updateProgress = { ...updateProgress, stage: "verifying" };
    });
    Events.On("wails:updater:installing", () => {
      updateProgress = { ...updateProgress, stage: "installing" };
    });
    Events.On("wails:updater:update-ready", () => {
      updateProgress = { ...updateProgress, stage: "ready" };
      $updateStatus = { ...$updateStatus, state: "ready" };
    });
    Events.On("wails:updater:no-update", () => {
      updateProgress = { ...updateProgress, stage: "up-to-date" };
      $updateStatus = { ...$updateStatus, state: "up-to-date" };
    });
    Events.On("wails:updater:error", (event) => {
      const info = event.data as { message?: string };
      updateProgress = { ...updateProgress, stage: "error", error: info.message ?? "Update failed" };
      $updateStatus = { ...$updateStatus, state: "error", error: info.message ?? "Update failed" };
    });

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
    {@render children()}
  </div>
{:else}
  <main class="startup-screen" out:fade={{ duration: 260 }}>
    <header class="startup-header">
      <div class="startup-brand">
        <span class="brand-icon" aria-hidden="true">V</span>
        <strong>Voice to Text</strong>
      </div>
      <span class={["startup-not-ready", { failed: !initializing }]}>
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
            ? updateProgress.stage === "checking"
              ? "Checking GitHub for updates…"
              : updateProgress.stage === "downloading"
                ? "Downloading the latest update…"
                : updateProgress.stage === "verifying"
                  ? "Verifying the downloaded update…"
                  : updateProgress.stage === "installing"
                    ? "Preparing the update…"
                    : "Loading and warming up the offline speech recognition and speech output components."
            : "The app is not ready. Review the startup log and retry initialization."}
        </p>
        {#if updateProgress.stage !== ""}
          <div class="startup-update-progress">
            <div class="startup-update-heading">
              <strong>
                {updateProgress.stage === "checking" ? "Checking for updates"
                  : updateProgress.stage === "available" ? ("Update " + updateProgress.version + " found")
                  : updateProgress.stage === "downloading" ? "Downloading update"
                  : updateProgress.stage === "verifying" ? "Verifying update"
                  : updateProgress.stage === "installing" ? "Preparing update"
                  : updateProgress.stage === "ready" ? "Update ready"
                  : updateProgress.stage === "up-to-date" ? "Application is up to date"
                  : updateProgress.stage === "error" ? "Update check failed"
                  : "Update"}
              </strong>
              {#if updateProgress.stage === "downloading" && updateProgress.total > 0}
                <span>{Math.min(100, Math.round((updateProgress.written / updateProgress.total) * 100))}%</span>
              {/if}
            </div>
            {#if updateProgress.stage === "downloading"}
              <progress max={updateProgress.total || 1} value={updateProgress.written}></progress>
            {:else if updateProgress.stage === "error"}
              <p>{updateProgress.error}</p>
            {/if}
          </div>
        {/if}
        {#if !initializing}
          <button class="startup-retry" type="button" onclick={() => void initialize()}>
            Retry initialization
          </button>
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
