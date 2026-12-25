import type { ConfigOptions } from "#types/ConfigOptions.js";
import type { Macro } from "#types/Macro.js";
import type { Translations } from "#types/Translations.js";
import type { KeyboardBackendStatus } from "#types/App.js";

export interface BootstrapData {
  config: ConfigOptions;
  macros: Array<Macro>;
  translations: Translations;
  appVersion: string;
  wailsVersion: string;
  startupDate: string;
  mode: "development" | "production";
  keyboardBackendStatus: KeyboardBackendStatus;
  speechEngineStatus: {
    recognitionEngine: string;
    recognitionReady: boolean;
    synthesisEngine: string;
    synthesisEnabled: boolean;
    synthesisReady: boolean;
    synthesisVoice: string;
  };
}
