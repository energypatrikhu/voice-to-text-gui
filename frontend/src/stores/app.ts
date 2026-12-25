import { writable } from "svelte/store";

import type { App } from "#types/App.js";
import type { Writable } from "svelte/store";

const app = <Writable<App>>writable({ ready: false });
export default app;
