import type { ConfigOptions } from "$types/ConfigOptions";
import type { Macro } from "$types/Macro";
import type { Translations } from "$types/Translations";
import type { KeyboardBackendStatus, NativeRuntimeUpdateStatus } from "$types/App";

export interface BootstrapData {
  config: ConfigOptions;
  macros: Array<Macro>;
  translations: Translations;
  appVersion: string;
  wailsVersion: string;
  startupDate: string;
  mode: "development" | "production";
  keyboardBackendStatus: KeyboardBackendStatus;
  nativeRuntimeUpdates: NativeRuntimeUpdateStatus;
}
