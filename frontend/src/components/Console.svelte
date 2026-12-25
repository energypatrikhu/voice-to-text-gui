<svelte:options runes={true} />
<script lang="ts">
  import { onMount, tick } from "svelte";
  import Highlight from "svelte-highlight";
  import languageJson from "svelte-highlight/languages/json";
  import languagePlaintext from "svelte-highlight/languages/plaintext";
  import "svelte-highlight/styles/github.css";
  import { dateToLocale } from "#libs/functions/dateToLocale.js";
  import { eConsole } from "#stores/console.js";
  import config from "#stores/config.js";

  let consoleWrapper: HTMLDivElement;
  let isHungarian = $derived($config.feedback?.language === "hu");

  onMount(() => {
    let scrollQueued = false;
    const unsubscribe = eConsole.subscribe(() => {
      if (scrollQueued) return;
      scrollQueued = true;
      void tick().then(() => {
        scrollQueued = false;
        if (consoleWrapper) consoleWrapper.scrollTop = consoleWrapper.scrollHeight;
      });
    });
    return unsubscribe;
  });
</script>

<div bind:this={consoleWrapper} class="activity-feed">
  {#if $eConsole.length === 0}
    <div class="activity-empty">
      <div class="activity-empty-mark" aria-hidden="true">⌁</div>
      <h3>{isHungarian ? "Még nincs aktivitás" : "No activity yet"}</h3>
      <p>
        {isHungarian
          ? "A felismerési események, állapotüzenetek és hibák itt jelennek meg."
          : "Recognition events, status messages and errors will appear here."}
      </p>
    </div>
  {:else}
    {#each $eConsole as { type, severity, timestamp, lang, textArray }}
      <article
        class={["activity-entry", {
          error: severity === "Error",
          warning: severity === "Warning",
        }]}
      >
        <span class="activity-entry-mark" aria-hidden="true"></span>
        <div class="activity-entry-body">
          <div class="activity-entry-meta">
            <span class="severity">{severity}</span>
            <span>{type}</span>
            <span>{dateToLocale(timestamp)}</span>
            {#if type === "Debug"}<span>DEBUG</span>{/if}
          </div>
          <div class="activity-entry-code">
            <Highlight
              class="activity-entry-code"
              language={lang === "json" ? languageJson : languagePlaintext}
              code={textArray.join(" ")}
            />
          </div>
        </div>
      </article>
    {/each}
  {/if}
</div>
