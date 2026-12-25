import { Call } from "@wailsio/runtime";

export type DesktopMethod =
  | "Initialize"
  | "GetKeyboardBackendStatus"
  | "GetSpeechEngineStatus"
  | "SelectKeyboardBackend"
  | "InstallKeyboardBackendDriver"
  | "ListAvailableWindows"
  | "SetShortcutRecording"
  | "SaveConfig"
  | "SaveMacros"
  | "AppendLog"
  | "SubmitText"
  | "SelectAudioFile"
  | "PlayTest"
  | "CheckForUpdates"
  | "InstallUpdate";

export function callDesktop<T>(
  method:
    | "Initialize"
    | "GetKeyboardBackendStatus"
    | "GetSpeechEngineStatus"
    | "SelectKeyboardBackend"
    | "InstallKeyboardBackendDriver"
    | "ListAvailableWindows"
    | "CheckForUpdates"
    | "InstallUpdate",
  ...args: Array<unknown>
): Promise<T> {
  return Call.ByName(`main.DesktopService.${method}`, ...args) as Promise<T>;
}

export function invokeDesktop(
  method: Exclude<
    DesktopMethod,
    | "Initialize"
    | "GetKeyboardBackendStatus"
    | "SelectKeyboardBackend"
    | "InstallKeyboardBackendDriver"
    | "ListAvailableWindows"
  >,
  ...args: Array<unknown>
): void {
  void Call.ByName(`main.DesktopService.${method}`, ...args).catch(
    (error: unknown) => console.error(`Wails call ${method} failed:`, error),
  );
}
