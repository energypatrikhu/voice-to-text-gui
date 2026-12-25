<svelte:options runes={true} />
<script lang="ts">
  import Header from "#components/Header.svelte";
  import Layout from "#components/Layout.svelte";
  import Button from "#components/Modal/Button.svelte";
  import Input from "#components/Modal/Input.svelte";
  import Option from "#components/Modal/Option.svelte";
  import Select from "#components/Modal/Select.svelte";
  import KeyboardShortcuts from "#components/Settings/KeyboardShortcuts.svelte";
  import Macros from "#components/Settings/Macros.svelte";
  import GameChatPrefixes from "#components/Settings/GameChatPrefixes.svelte";
  import Section from "#components/Settings/Section.svelte";
  import SubSection from "#components/Settings/SubSection.svelte";
  import WordsPhrasesWindows from "#components/Settings/WordsPhrasesWindows.svelte";
  import app from "#stores/app.js";
  import config from "#stores/config.js";
  import macros from "#stores/macros.js";
  import translations from "#stores/translations.js";
  import { callDesktop, invokeDesktop } from "#libs/backend.js";
  import type { KeyboardBackendStatus } from "#types/App.js";
  import { updateStatus } from "#stores/update.js";

  type KeyboardBackend = "winapi" | "interception";

  let installingBackend = $state<"interception" | null>(null);
  let selectingBackend = $state<KeyboardBackend | null>(null);
  let backendInstallError = $state("");
  let updateActionError = $state("");

  async function checkForUpdates() {
    updateActionError = "";
    try { await callDesktop("CheckForUpdates"); }
    catch (error) { updateActionError = error instanceof Error ? error.message : String(error); }
  }

  async function installUpdate() {
    updateActionError = "";
    try { await callDesktop("InstallUpdate"); }
    catch (error) { updateActionError = error instanceof Error ? error.message : String(error); }
  }

  async function selectKeyboardBackend(backend: KeyboardBackend) {
    if (selectingBackend !== null || installingBackend !== null) return;

    selectingBackend = backend;
    backendInstallError = "";
    try {
      const status = await callDesktop<KeyboardBackendStatus>(
        "SelectKeyboardBackend",
        backend,
      );
      $app.keyboardBackendStatus = status;
    } catch (error) {
      backendInstallError =
        error instanceof Error ? error.message : String(error);

      try {
        $app.keyboardBackendStatus = await callDesktop<KeyboardBackendStatus>(
          "GetKeyboardBackendStatus",
        );
      } catch {
        // Keep the last confirmed backend state.
      }
    } finally {
      selectingBackend = null;
    }
  }

  async function installKeyboardDriver(backend: "interception") {
    if (installingBackend !== null) return;

    installingBackend = backend;
    backendInstallError = "";

    try {
      const status = await callDesktop<KeyboardBackendStatus>(
        "InstallKeyboardBackendDriver",
        backend,
      );
      $app.keyboardBackendStatus = status;

    } catch (error) {
      backendInstallError =
        error instanceof Error ? error.message : String(error);

      try {
        $app.keyboardBackendStatus = await callDesktop<KeyboardBackendStatus>(
          "GetKeyboardBackendStatus",
        );
      } catch {
        // Keep the last known status when the backend cannot be queried.
      }
    } finally {
      installingBackend = null;
    }
  }
</script>

<Header />

<Layout>
  <div class="settings-page">
    <header class="settings-page-heading">
      <div>
        <p class="eyebrow">
          <span class="eyebrow-index">SETUP</span>
          { $config.feedback.language === "hu" ? "RENDSZERBEÁLLÍTÁSOK" : "SYSTEM PREFERENCES" }
        </p>
        <h1 class="page-title">{$translations.navigation.settings}</h1>
        <p class="page-description">
          {$config.feedback.language === "hu"
            ? "A felismerés, a billentyűzetes bevitel és a szövegfeldolgozás részletes beállításai."
            : "Fine-tune speech recognition, keyboard input and text processing."}
        </p>
      </div>
      <div class="settings-save-note">
        <span></span>
        {$config.feedback.language === "hu" ? "A módosítások automatikusan mentődnek" : "Changes are saved automatically"}
      </div>
    </header>

    <div class="settings-layout">
    <nav class="settings-index" aria-label="Settings sections">
      <a href="#logs">01 · {$translations.settings.logs.this.name}</a>
      <a href="#input">02 · {$translations.settings.input.this.name}</a>
      <a href="#output">03 · {$translations.settings.output.this.name}</a>
      <a href="#feedback">04 · {$translations.settings.feedback.this.name}</a>
      <a href="#recognition">05 · {$translations.settings.speechRecognition.this.name}</a>
      <a href="#windows">06 · {$translations.settings.windowAllowList.this.name}</a>
      <a href="#commands">07 · {$translations.settings.commands.this.name}</a>
      <a href="#macros">08 · {$translations.settings.macros.this.name}</a>
      <a href="#others">09 · {$translations.settings.others.this.name}</a>
      <a href="#updates">10 · { $config.feedback.language === "hu" ? "Frissítések" : "Updates" }</a>
    </nav>
      <div class="settings-content">
    <Section id="logs">
      {#snippet title()}
<span>{$translations.settings.logs.this.name}</span>
      {/snippet}
      {#snippet description()}
<span
        >{$translations.settings.logs.this.description}</span
      >
      {/snippet}

      {#snippet content()}
<div>
        <SubSection>
          {#snippet title()}
<span>{$translations.settings.logs.debug.name}</span>
          {/snippet}
          {#snippet description()}
<span
            >{$translations.settings.logs.debug.description}</span
          >
          {/snippet}

          {#snippet content()}
<Select
            bind:value={$config.logs.debug}
          >
            <Option value={true}>{$translations.states.enable}</Option>
            <Option value={false}>{$translations.states.disable}</Option>
          </Select>
          {/snippet}
        </SubSection>

        <SubSection>
          {#snippet title()}
<span>{$translations.settings.logs.saveToFile.name}</span
          >
          {/snippet}
          {#snippet description()}
<span
            >{$translations.settings.logs.saveToFile.description}</span
          >
          {/snippet}

          {#snippet content()}
<Select
            bind:value={$config.logs.saveToFile}
          >
            <Option value={true}>{$translations.states.enable}</Option>
            <Option value={false}>{$translations.states.disable}</Option>
          </Select>
          {/snippet}
        </SubSection>
      </div>
      {/snippet}
    </Section>

    <Section id="input">
      {#snippet title()}
<span>{$translations.settings.input.this.name}</span>
      {/snippet}
      {#snippet description()}
<span
        >{$translations.settings.input.this.description}</span
      >
      {/snippet}

      {#snippet content()}
<div>
        <SubSection>
          {#snippet title()}
<span
            >{$translations.settings.input.holdToActivate.name}</span
          >
          {/snippet}
          {#snippet description()}
<span
            >{$translations.settings.input.holdToActivate.description}</span
          >
          {/snippet}

          {#snippet content()}
<Select
            bind:value={$config.input.holdToActivate}
          >
            <Option value={true}>{$translations.states.enable}</Option>
            <Option value={false}>{$translations.states.disable}</Option>
          </Select>
          {/snippet}
        </SubSection>

        

        <SubSection wide>
          {#snippet title()}
<span
            >{$translations.settings.input.keyboardShortcuts.name}</span
          >
          {/snippet}
          {#snippet description()}
<span
            >{$translations.settings.input.keyboardShortcuts.description}</span
          >
          {/snippet}

          {#snippet content()}
<KeyboardShortcuts
            bind:keyboardShortcuts={$config.input.keyboardShortcuts}
          />
          {/snippet}
        </SubSection>

        <SubSection>
          {#snippet title()}
<span
            >{$translations.settings.input.autoRelease.name}</span
          >
          {/snippet}
          {#snippet description()}
<span
            >{$translations.settings.input.autoRelease.description}</span
          >
          {/snippet}

          {#snippet content()}
<Select
            bind:value={$config.input.autoRelease.enabled}
          >
            <Option value={true}>{$translations.states.enable}</Option>
            <Option value={false}>{$translations.states.disable}</Option>
          </Select>
          {/snippet}
        </SubSection>

        <SubSection>
          {#snippet title()}
<span
            >{$translations.settings.input.releaseTime.name}</span
          >
          {/snippet}
          {#snippet description()}
<span
            >{$translations.settings.input.releaseTime.description}</span
          >
          {/snippet}

          {#snippet content()}
<Input
            bind:value={$config.input.autoRelease.releaseTime}
            type="number"
            text={$translations.time.normal.s}
            textPos="after"
            disabled={!$config.input.autoRelease.enabled}
          />
          {/snippet}
        </SubSection>
      </div>
      {/snippet}
    </Section>

    <Section id="output">
      {#snippet title()}
<span>{$translations.settings.output.this.name}</span>
      {/snippet}
      {#snippet description()}
<span
        >{$translations.settings.output.this.description}</span
      >
      {/snippet}

      {#snippet content()}
<div>
        <SubSection>
          {#snippet title()}
<span>{$translations.settings.output.textMode.name}</span>
          {/snippet}
          {#snippet description()}
<span
            >{$translations.settings.output.textMode.description}</span
          >
          {/snippet}

          {#snippet content()}
<Select
            bind:value={$config.output.textMode}
          >
            <Option value="typed">{$translations.settings.output.textMode.typed}</Option>
            <Option value="pasted">{$translations.settings.output.textMode.pasted}</Option>
          </Select>
          {/snippet}
        </SubSection>

        <SubSection>
          {#snippet title()}
<span>{$translations.settings.output.typingDelay.name}</span>
          {/snippet}
          {#snippet description()}
<span>{$translations.settings.output.typingDelay.description}</span>
          {/snippet}
          {#snippet content()}
<Input
            bind:value={$config.output.typingDelay}
            type="number"
            text={$translations.time.normal.ms}
            textPos="after"
            disabled={$config.output.textMode !== 'typed'}
          />
          {/snippet}
        </SubSection>
<SubSection>
          {#snippet title()}
<span>{$translations.settings.input.delay.name}</span>
          {/snippet}
          {#snippet description()}
<span>{$translations.settings.input.delay.description}</span>
          {/snippet}
          {#snippet content()}
<Input
            bind:value={$config.input.delay}
            type="number"
            text={$translations.time.normal.ms}
            textPos="after"
          />
          {/snippet}
        </SubSection>

<SubSection>
          {#snippet title()}
<span
            >{$translations.settings.others.keyboardBackend.name}</span
          >
          {/snippet}
          {#snippet description()}
<span
            >{$translations.settings.others.keyboardBackend.description}</span
          >
          {/snippet}

          {#snippet content()}
<div class="backend-selector">
            <div class="backend-choice-group" role="group" aria-label="Keyboard output backend">
              <button
                type="button"
                aria-pressed={($app.keyboardBackendStatus?.selectedBackend ?? $config.others.keyboardBackend) === "winapi"}
                disabled={installingBackend !== null || selectingBackend !== null}
                onclick={() => void selectKeyboardBackend("winapi")}
                class={{ active: ($app.keyboardBackendStatus?.selectedBackend ?? $config.others.keyboardBackend) === "winapi" }}
              >
                {$translations.settings.others.keyboardBackend.winapi}
              </button>
              <button
                type="button"
                aria-pressed={($app.keyboardBackendStatus?.selectedBackend ?? $config.others.keyboardBackend) === "interception"}
                disabled={installingBackend !== null || selectingBackend !== null}
                onclick={() => void selectKeyboardBackend("interception")}
                class={{ active: ($app.keyboardBackendStatus?.selectedBackend ?? $config.others.keyboardBackend) === "interception" }}
              >
                {$translations.settings.others.keyboardBackend.interception}
              </button>
            </div>

            {#if selectingBackend}
              <p class="backend-state pending">
                { $config.feedback.language === "hu" ? "Billentyűzet backend aktiválása..." : "Activating keyboard backend..." }
              </p>
            {:else}
              <p
                class={["backend-state", { ready: $app.keyboardBackendStatus?.activeBackend === "winapi" || $app.keyboardBackendStatus?.activeBackend === "interception", failed: !$app.keyboardBackendStatus?.activeBackend }]}
              >
                <span class="backend-state-dot"></span>
                { $config.feedback.language === "hu" ? "Aktív backend: " : "Active backend: " }
                {#if $app.keyboardBackendStatus?.activeBackend === "interception"}
                  Interception
                {:else if $app.keyboardBackendStatus?.activeBackend === "winapi"}
                  Windows API
                {:else}
                  { $config.feedback.language === "hu" ? "Nem aktív" : "Not active" }
                {/if}
              </p>
            {/if}

            {#if $app.keyboardBackendStatus?.error}
              <p class="backend-error">{$app.keyboardBackendStatus.error}</p>
            {/if}

            <div class="backend-driver-row">
              {#if $app.keyboardBackendStatus?.interceptionDriverInstalled}
                <span class="backend-driver-installed">
                  {$translations.settings.others.keyboardBackend.installed}
                </span>
              {:else}
                <span class="backend-driver-missing">
                  {$translations.settings.others.keyboardBackend.notInstalled}
                </span>
                <Button
                  type="button"
                  disabled={installingBackend !== null || selectingBackend !== null}
                  loading={installingBackend === "interception"}
                  onclick={() => void installKeyboardDriver("interception")}
                >
                  {installingBackend === "interception"
                    ? $translations.settings.others.keyboardBackend.installing
                    : $translations.settings.others.keyboardBackend.installDriver}
                </Button>
              {/if}
            </div>
            <p class="backend-restart-note">
              {$translations.settings.others.keyboardBackend.restartNote}
            </p>
            {#if backendInstallError}
              <p class="backend-error">{backendInstallError}</p>
            {/if}
          </div>
          {/snippet}
        </SubSection>
      </div>
      {/snippet}
    </Section>

    <Section id="feedback">
      {#snippet title()}
<span>{$translations.settings.feedback.this.name}</span>
      {/snippet}
      {#snippet description()}
<span
        >{$translations.settings.feedback.this.description}</span
      >
      {/snippet}

      {#snippet content()}
<div>
        <SubSection>
          {#snippet title()}
<span>{$translations.settings.feedback.sounds.name}</span
          >
          {/snippet}
          {#snippet description()}
<span
            >{$translations.settings.feedback.sounds.description}</span
          >
          {/snippet}

          {#snippet content()}
<div>
            <Select bind:value={$config.feedback.sounds.enabled}>
              <Option value={true}>{$translations.states.enable}</Option>
              <Option value={false}>{$translations.states.disable}</Option>
            </Select>
          </div>
          {/snippet}
        </SubSection>

        <SubSection>
          {#snippet title()}
<span
            >{$translations.settings.feedback.sounds.audioMode.name}</span
          >
          {/snippet}
          {#snippet description()}
<span
            >{$translations.settings.feedback.sounds.audioMode
              .description}</span
          >
          {/snippet}

          {#snippet content()}
<div>
            <Select
              bind:value={$config.feedback.sounds.mode}
              disabled={!$config.feedback.sounds.enabled}
            >
              <Option value="default">{$translations.states.default}</Option>
              <Option value="custom">{$translations.states.custom}</Option>
            </Select>
          </div>
          {/snippet}
        </SubSection>

        <SubSection>
          {#snippet title()}
<span
            >{$translations.settings.feedback.sounds.audioVolume.name}</span
          >
          {/snippet}
          {#snippet description()}
<span
            >{$translations.settings.feedback.sounds.audioVolume
              .description}</span
          >
          {/snippet}

          {#snippet content()}
<div>
            <div class="flex gap-1">
              <input
                class="w-32"
                type="range"
                min="0"
                max="1"
                step="0.01"
                bind:value={$config.feedback.sounds.volume}
                disabled={!$config.feedback.sounds.enabled}
              />
              <span>{Math.round($config.feedback.sounds.volume * 100)}%</span>
            </div>
          </div>
          {/snippet}
        </SubSection>

        {#if $config.feedback.sounds.mode === "custom" && $config.feedback.sounds.enabled}
          <SubSection>
            {#snippet title()}
<span
              >{$translations.settings.feedback.sounds.customAudioFile
                .name}</span
            >
            {/snippet}
            {#snippet description()}
<span
              >{$translations.settings.feedback.sounds.customAudioFile
                .description}</span
            >
            {/snippet}

            {#snippet content()}
<div>
              <div class="flex gap-1">
                <Button
                  onclick={function () {
                    invokeDesktop("SelectAudioFile");
                  }}
                >
                  {$translations.settings.feedback.sounds.customAudioFile
                    .select}
                </Button>
                {#if $config.feedback.sounds.file.filepath !== null}
                  <Button
                    onclick={function () {
                      $config.feedback.sounds.file = {
                        filepath: null,
                        basepath: null,
                        basename: null,
                      };
                    }}
                    btnType="cancel"
                  >
                    {$translations.buttons.reset}
                  </Button>
                  <Button
                    onclick={function () {
                      invokeDesktop("PlayTest");
                    }}
                  >
                    Test
                  </Button>
                {/if}
              </div>
              <span
                >{$translations.settings.feedback.sounds.customAudioFile
                  .selected}:
                <span class="font-light"
                  >{$config.feedback.sounds.file.basename ?
                    $config.feedback.sounds.file.basename
                  : $translations.states.none}</span
                ></span
              >
            </div>
            {/snippet}
          </SubSection>
        {/if}

        <SubSection>
          {#snippet title()}
<span>{$translations.settings.feedback.speech.name}</span
          >
          {/snippet}
          {#snippet description()}
<span
            >{$translations.settings.feedback.speech.description}</span
          >
          {/snippet}

          {#snippet content()}
<Select
            bind:value={$config.feedback.speech.enabled}
          >
            <Option value={true}>{$translations.states.enable}</Option>
            <Option value={false}>{$translations.states.disable}</Option>
          </Select>
          {/snippet}
        </SubSection>

        <SubSection>
          {#snippet title()}
<span>{$translations.settings.feedback.volume.name}</span
          >
          {/snippet}
          {#snippet description()}
<span
            >{$translations.settings.feedback.volume.description}</span
          >
          {/snippet}

          {#snippet content()}
<div
            class="flex gap-1"
          >
            <input
              class="w-32"
              type="range"
              min="0"
              max="1"
              step="0.01"
              bind:value={$config.feedback.speech.volume}
              disabled={!$config.feedback.speech.enabled}
            />
            <span>{Math.round($config.feedback.speech.volume * 100)}%</span>
          </div>
          {/snippet}
        </SubSection>

        <SubSection>
          {#snippet title()}
<span
            >{$translations.settings.feedback.language.name}</span
          >
          {/snippet}
          {#snippet description()}
<span
            >{$translations.settings.feedback.language.description}</span
          >
          {/snippet}

          {#snippet content()}
<Select
            bind:value={$config.feedback.language}
          >
            <Option value="hu">Hungarian</Option>
            <Option value="en">English</Option>
          </Select>
          {/snippet}
        </SubSection>
      </div>
      {/snippet}
    </Section>

    <Section id="recognition">
      {#snippet title()}
<span
        >{$translations.settings.speechRecognition.this.name}</span
      >
      {/snippet}
      {#snippet description()}
<span
        >{$translations.settings.speechRecognition.this.description}</span
      >
      {/snippet}

      {#snippet content()}
<div>
        <SubSection wide>
          {#snippet title()}
<span
            >{$translations.settings.speechRecognition.customWordsAndPhrases
              .name}</span
          >
          {/snippet}
          {#snippet description()}
<span
            >{$translations.settings.speechRecognition.customWordsAndPhrases
              .description}</span
          >
          {/snippet}

          {#snippet content()}
<WordsPhrasesWindows
            bind:items={$config.speechRecognition.customWordsAndPhrases}
            itemName="customWordsAndPhrases"
          />
          {/snippet}
        </SubSection>
      </div>
      {/snippet}
    </Section>


    <Section id="windows">
      {#snippet title()}
<span
        >{$translations.settings.windowAllowList.this.name}</span
      >
      {/snippet}
      {#snippet description()}
<span
        >{$translations.settings.windowAllowList.this.description}</span
      >
      {/snippet}
      {#snippet extra()}
<div>
        <SubSection connectedSubSection={true}>
          {#snippet content()}
<Select
            bind:value={$config.windowAllowList.enabled}
          >
            <Option value={true}>{$translations.states.enable}</Option>
            <Option value={false}>{$translations.states.disable}</Option>
          </Select>
          {/snippet}
        </SubSection>
      </div>
      {/snippet}

      {#snippet content()}
<div>
        <SubSection wide>
          {#snippet title()}
<span
            >{$translations.settings.windowAllowList.windows.name}</span
          >
          {/snippet}
          {#snippet description()}
<span
            >{$translations.settings.windowAllowList.windows.description}</span
          >
          {/snippet}

          {#snippet content()}
<WordsPhrasesWindows
            disabled={!$config.windowAllowList.enabled}
            disabledText={'(' +
              $translations.settings.windowAllowList.this.name +
              ' ' +
              $translations.states.disabled.toLowerCase() +
              ')'}
            bind:items={$config.windowAllowList.windows}
            itemName="windows"
          />
          {/snippet}
        </SubSection>
      </div>
      {/snippet}
    </Section>

    <Section id="commands">
      {#snippet title()}
<span>{$translations.settings.commands.this.name}</span>
      {/snippet}
      {#snippet description()}
<span
        >{$translations.settings.commands.this.description}</span
      >
      {/snippet}
      {#snippet extra()}
<div>
        <SubSection connectedSubSection={true}>
          {#snippet content()}
<Select
            bind:value={$config.commands.enabled}
          >
            <Option value={true}>{$translations.states.enable}</Option>
            <Option value={false}>{$translations.states.disable}</Option>
          </Select>
          {/snippet}
        </SubSection>
      </div>
      {/snippet}

      {#snippet content()}
<div
        class="relative"
      >
        <SubSection>
          {#snippet title()}
<span>{$translations.settings.commands.prefix.name}</span
          >
          {/snippet}
          {#snippet description()}
<span
            >{$translations.settings.commands.prefix.description}</span
          >
          {/snippet}

          {#snippet content()}
<Input
            bind:value={$config.commands.prefix}
            disabled={!$config.commands.enabled}
          />
          {/snippet}
        </SubSection>

        <SubSection>
          {#snippet title()}
<span
            >{$translations.settings.commands.splitter.name}</span
          >
          {/snippet}
          {#snippet description()}
<span
            >{$translations.settings.commands.splitter.description}</span
          >
          {/snippet}

          {#snippet content()}
<Input
            bind:value={$config.commands.splitter}
            disabled={!$config.commands.enabled}
          />
          {/snippet}
        </SubSection>
      </div>
      {/snippet}
    </Section>

    <Section id="macros">
      {#snippet title()}
<span>{$translations.settings.macros.this.name}</span>
      {/snippet}
      {#snippet description()}
<span
        >{$translations.settings.macros.this.description}</span
      >
      {/snippet}
      {#snippet extra()}
<div>
        <SubSection connectedSubSection={true}>
          {#snippet content()}
<Select
            bind:value={$config.macros.enabled}
          >
            <Option value={true}>{$translations.states.enable}</Option>
            <Option value={false}>{$translations.states.disable}</Option>
          </Select>
          {/snippet}
        </SubSection>
      </div>
      {/snippet}

      {#snippet content()}
<div
        class="relative"
      >
        <SubSection wide>
          {#snippet title()}
<span>{$translations.settings.macros.macros.name}</span>
          {/snippet}
          {#snippet description()}
<span
            >{$translations.settings.macros.macros.description}</span
          >
          {/snippet}

          {#snippet content()}
<Macros
            bind:macros={$macros}
          />
          {/snippet}
        </SubSection>
      </div>
      {/snippet}
    </Section>

    <Section id="others" useSplitterLine={false}>
      {#snippet title()}
<span>{$translations.settings.others.this.name}</span>
      {/snippet}
      {#snippet description()}
<span
        >{$translations.settings.others.this.description}</span
      >
      {/snippet}

      {#snippet content()}
<div>
        <SubSection>
          {#snippet title()}
<span
            >{$translations.settings.others.mtaConsoleInputMode.name}</span
          >
          {/snippet}
          {#snippet description()}
<span
            >{$translations.settings.others.mtaConsoleInputMode
              .description}</span
          >
          {/snippet}

          {#snippet content()}
<Select
            bind:value={$config.others.mtaConsoleInputMode}
          >
            <Option value={true}>{$translations.states.enable}</Option>
            <Option value={false}>{$translations.states.disable}</Option>
          </Select>
          {/snippet}
        </SubSection>

<SubSection>
          {#snippet title()}
<span
            >{$translations.settings.replacers.gameChatPrefixes.name}</span
          >
          {/snippet}
          {#snippet description()}
<span
            >{$translations.settings.replacers.gameChatPrefixes
              .description}</span
          >
          {/snippet}

          {#snippet content()}
<Select
            bind:value={$config.replacers.gameChatPrefixes}
          >
            <Option value={true}>{$translations.states.enable}</Option>
            <Option value={false}>{$translations.states.disable}</Option>
          </Select>
          {/snippet}
        </SubSection>

        <SubSection wide>
          {#snippet title()}
            <span>{$translations.settings.replacers.gameChatPrefixMappings.name}</span>
          {/snippet}
          {#snippet content()}
            <GameChatPrefixes bind:mappings={$config.replacers.gameChatPrefixMappings} />
          {/snippet}
        </SubSection>

        <SubSection>
          {#snippet title()}
<span
            >{$translations.settings.others.showActiveButtons.name}</span
          >
          {/snippet}
          {#snippet description()}
<span
            >{$translations.settings.others.showActiveButtons.description}</span
          >
          {/snippet}

          {#snippet content()}
<Select
            bind:value={$config.others.showActiveButtons}
          >
            <Option value={true}>{$translations.states.enable}</Option>
            <Option value={false}>{$translations.states.disable}</Option>
          </Select>
          {/snippet}
        </SubSection>

        
      </div>
      {/snippet}
    </Section>
        <Section id="updates" useSplitterLine={false}>
          {#snippet title()}
            <span>{ $config.feedback.language === "hu" ? "Frissítések" : "Updates" }</span>
          {/snippet}
          {#snippet description()}
            <span>
              { $config.feedback.language === "hu"
                ? "Automatikus frissítéskeresés a GitHub kiadásokból. A telepítés csak külön gombnyomásra indul."
                : "Automatically check GitHub Releases. Updates are installed only when you explicitly start them." }
            </span>
          {/snippet}
          {#snippet content()}
            <div>
              <SubSection>
                {#snippet title()}
                  <span>{ $config.feedback.language === "hu" ? "Keresés indításkor" : "Check on startup" }</span>
                {/snippet}
                {#snippet description()}
                  <span>{ $config.feedback.language === "hu" ? "Frissítések keresése az alkalmazás indításakor." : "Check for updates while the application is starting." }</span>
                {/snippet}
                {#snippet content()}
                  <Select bind:value={$config.update.checkOnStartup}>
                    <Option value={true}>{$translations.states.enable}</Option>
                    <Option value={false}>{$translations.states.disable}</Option>
                  </Select>
                {/snippet}
              </SubSection>
              <SubSection>
                {#snippet title()}
                  <span>{ $config.feedback.language === "hu" ? "Automatikus keresés" : "Automatic checks" }</span>
                {/snippet}
                {#snippet description()}
                  <span>{ $config.feedback.language === "hu" ? "Rendszeres háttérben történő frissítéskeresés. A letöltés és telepítés nem automatikus." : "Periodically check for updates in the background. Downloads and installation are never automatic." }</span>
                {/snippet}
                {#snippet content()}
                  <Select bind:value={$config.update.autoCheck}>
                    <Option value={true}>{$translations.states.enable}</Option>
                    <Option value={false}>{$translations.states.disable}</Option>
                  </Select>
                {/snippet}
              </SubSection>
              {#if $config.update.autoCheck}
                <SubSection>
                  {#snippet title()}
                    <span>{ $config.feedback.language === "hu" ? "Keresési időköz" : "Check interval" }</span>
                  {/snippet}
                  {#snippet description()}
                    <span>{ $config.feedback.language === "hu" ? "Percekben megadva (legalább 1, legfeljebb 10080)." : "In minutes (minimum 1, maximum 10080)." }</span>
                  {/snippet}
                  {#snippet content()}
                    <Input type="number" bind:value={$config.update.checkInterval} />
                  {/snippet}
                </SubSection>
              {/if}
              <SubSection>
                {#snippet title()}
                  <span>{ $config.feedback.language === "hu" ? "Előzetes kiadások" : "Prerelease versions" }</span>
                {/snippet}
                {#snippet description()}
                  <span>{ $config.feedback.language === "hu" ? "A stabil kiadások mellett a GitHub előzetes kiadásait is figyelembe veszi." : "Include GitHub prereleases as well as stable releases." }</span>
                {/snippet}
                {#snippet content()}
                  <Select bind:value={$config.update.allowPrerelease}>
                    <Option value={true}>{$translations.states.enable}</Option>
                    <Option value={false}>{$translations.states.disable}</Option>
                  </Select>
                {/snippet}
              </SubSection>
              <SubSection>
                {#snippet content()}
                  <div class="flex flex-wrap items-center gap-3">
                    <Button type="button" disabled={$updateStatus.state === "checking" || $updateStatus.state === "downloading"} loading={$updateStatus.state === "checking"} onclick={checkForUpdates}>
                      { $config.feedback.language === "hu" ? "Frissítések keresése most" : "Check for updates now" }
                    </Button>
                    {#if $updateStatus.state === "available"}
                      <Button type="button" onclick={installUpdate}>
                        { $config.feedback.language === "hu" ? "Frissítés telepítése (" + $updateStatus.version + ")" : "Install update (" + $updateStatus.version + ")" }
                      </Button>
                    {:else if $updateStatus.state === "checking"}
                      <span class="text-sm text-neutral-400">{ $config.feedback.language === "hu" ? "Frissítések keresése..." : "Checking for updates..." }</span>
                    {:else if $updateStatus.state === "downloading"}
                      <span class="text-sm text-neutral-400">{ $config.feedback.language === "hu" ? "Frissítés letöltése..." : "Downloading update..." }</span>
                    {:else if $updateStatus.state === "ready"}
                      <span class="text-sm text-neutral-400">{ $config.feedback.language === "hu" ? "A frissítés telepítésre kész." : "The update is ready to apply." }</span>
                    {:else if $updateStatus.state === "up-to-date"}
                      <span class="text-sm text-neutral-400">{ $config.feedback.language === "hu" ? "Az alkalmazás naprakész." : "The application is up to date." }</span>
                    {/if}
                  </div>
                  {#if $updateStatus.state === "error" || updateActionError}
                    <p class="mt-2 text-sm text-red-400">{updateActionError || $updateStatus.error}</p>
                  {/if}
                {/snippet}
              </SubSection>
            </div>
          {/snippet}
        </Section>
      </div>
    </div>
  </div>
</Layout>
