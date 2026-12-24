<script lang="ts">
  import { Events } from "@wailsio/runtime";
  import { onMount } from "svelte";
  import Loading from "$components/Loading.svelte";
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
      console.error("Could not initialize the desktop backend:", error);
    }
  }
</script>

{#if ready}
  <slot />
{:else}
  <div class="absolute flex justify-center items-center h-full w-full">
    <Loading />
  </div>
{/if}
