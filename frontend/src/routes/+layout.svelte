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
  import type { KeyboardBackendStatus } from "$types/App";
  import type { ConfigOptions } from "$types/ConfigOptions";
  import type { Translations } from "$types/Translations";
  import "../app.css";

  let ready = false;
  let initializing = true;
  let initializationError = "";

  onMount(() => {
    window.audioPlayback = new Audio();

    window.addEventListener("mouseup", (mouseEvent) => {
      if ([1, 3, 4].includes(mouseEvent.button)) {
        mouseEvent.preventDefault();
        mouseEvent.stopPropagation();
      }
    });

    document.addEventListener("auxclick", (mouseEvent) => {
      mouseEvent.preventDefault();
      mouseEvent.stopPropagation();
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
    <slot />
  </div>
{:else}
  <main class="startup-screen" out:fade={{ duration: 260 }}>
    <div class="startup-indicator">
      {#if initializing}
        <Loading class="startup-spinner" />
      {:else}
        <button
          class="startup-retry"
          type="button"
          aria-label="Retry initialization"
          on:click={() => void initialize()}
        >
          Retry
        </button>
      {/if}
    </div>

    <section class="startup-console-panel" aria-label="Startup log">
      <Console />
    </section>
  </main>
{/if}
