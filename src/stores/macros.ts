import { browser } from "$app/environment";
import app from "$stores/app";
import { invokeDesktop } from "$libs/backend";
import { get, writable } from "svelte/store";

import type { Macro } from "$types/Macro";
import type { Writable } from "svelte/store";

const macros = <Writable<Array<Macro>>>writable([]);
export default macros;

macros.subscribe(function (values) {
  if (browser && get(app).ready) {
    invokeDesktop("SaveMacros", values);
  }
});
