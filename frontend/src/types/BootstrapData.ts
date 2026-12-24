import type { ConfigOptions } from "$types/ConfigOptions";
import type { Macro } from "$types/Macro";
import type { Translations } from "$types/Translations";

export interface BootstrapData {
  config: ConfigOptions;
  macros: Array<Macro>;
  translations: Translations;
  appVersion: string;
  wailsVersion: string;
  startupDate: string;
  mode: "development" | "production";
  interceptionDriverInstalled: boolean;
  interceptionActive: boolean;
}
