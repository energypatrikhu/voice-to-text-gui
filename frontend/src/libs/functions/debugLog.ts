import { saveToLogFile } from "#libs/functions/saveToLogFile.js";
import config from "#stores/config.js";
import { get } from "svelte/store";

export function debugLog(...messages: any) {
  if (!get(config).logs.debug) return;
  saveToLogFile("::debug::", ...messages);
}
