import { convertTextArray } from "$libs/functions/convertTextArray";
import { getLocaleTime } from "$libs/functions/getLocaleTime";
import { writable } from "svelte/store";

import type { Console } from "$types/Console";
import type { Writable } from "svelte/store";

export const eConsole = <Writable<Array<Console>>>writable([]);

export function updateConsoleStore(partialConsoleData: Partial<Console>) {
  const consoleData = {
    severity: partialConsoleData.severity!,
    type: partialConsoleData.type!,
    lang: partialConsoleData.lang ?? "txt",
    timestamp: Date.now(),
    dateTime: getLocaleTime(),
    textArray: convertTextArray(partialConsoleData.textArray!),
  };

  eConsole.update(function (_eConsole) {
    _eConsole.push(consoleData);
    return _eConsole;
  });

  return consoleData;
}
