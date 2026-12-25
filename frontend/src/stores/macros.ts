import { browser } from "$app/env";
import app from "#stores/app.js";
import { invokeDesktop } from "#libs/backend.js";
import { get, writable } from "svelte/store";

import type { Macro } from "#types/Macro.js";
import type { Writable } from "svelte/store";

const macros = <Writable<Array<Macro>>>writable([]);
export default macros;

macros.subscribe(function (values) {
  if (browser && get(app).ready) {
    invokeDesktop("SaveMacros", values);
  }
});
