import { Call } from "@wailsio/runtime";

export type DesktopMethod =
  | "Initialize"
  | "GetKeyboardBackendStatus"
  | "InstallKeyboardBackendDriver"
  | "OpenVirtualHIDControl"
  | "SaveConfig"
  | "SaveMacros"
  | "AppendLog"
  | "SubmitText"
  | "SelectAudioFile"
  | "PlayTest";

export function callDesktop<T>(
  method: "Initialize" | "GetKeyboardBackendStatus" | "InstallKeyboardBackendDriver" | "OpenVirtualHIDControl",
  ...args: Array<unknown>
): Promise<T> {
  return Call.ByName(`main.DesktopService.${method}`, ...args) as Promise<T>;
}

export function invokeDesktop(
  method: Exclude<DesktopMethod, "Initialize" | "GetKeyboardBackendStatus" | "InstallKeyboardBackendDriver" | "OpenVirtualHIDControl">,
  ...args: Array<unknown>
): void {
  void Call.ByName(`main.DesktopService.${method}`, ...args).catch(
    (error: unknown) => console.error(`Wails call ${method} failed:`, error),
  );
}
