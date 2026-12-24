import { browser } from "$app/environment";
import app from "$stores/app";
import { invokeDesktop } from "$libs/backend";
import { get, writable } from "svelte/store";

import type { ConfigOptions } from "$types/ConfigOptions";
import type { Writable } from "svelte/store";

const config = <Writable<ConfigOptions>>writable({});
export default config;

config.subscribe(function (values) {
  if (browser && get(app).ready) {
    invokeDesktop("SaveConfig", values);
  }
});
