import { dateToLocale } from "#libs/functions/dateToLocale.js";
import app from "#stores/app.js";
import config from "#stores/config.js";
import { cDebugLog, cError, cLog } from "#stores/console.js";
import { get } from "svelte/store";
import { invokeDesktop } from "#libs/backend.js";

export function saveToLogFile(
  type: "::debug::" | "::normal::",
  ...messages: Array<any>
) {
  const msgData =
    type === "::normal::"
      ? cLog(...messages)
      : type === "::debug::"
      ? cDebugLog(...messages)
      : cError("Wrong log type!");

  if (messages.length > 0 && get(config).logs.saveToFile) {
    const filename = get(app).startupDate + ".log";

    invokeDesktop("AppendLog", {
      filename,
      ...msgData,
      timestamp: dateToLocale(msgData.timestamp),
    });
  }
}
