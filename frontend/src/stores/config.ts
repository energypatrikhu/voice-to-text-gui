import { browser } from "$app/env";
import app from "#stores/app.js";
import { invokeDesktop } from "#libs/backend.js";
import { get, writable } from "svelte/store";

import type { ConfigOptions } from "#types/ConfigOptions.js";
import type { Writable } from "svelte/store";

const config = <Writable<ConfigOptions>>writable({});
export default config;

config.subscribe(function (values) {
  if (browser && get(app).ready) {
    invokeDesktop("SaveConfig", values);
  }
});
