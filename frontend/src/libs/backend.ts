import { Call } from "@wailsio/runtime";

export type DesktopMethod =
  | "Initialize"
  | "SaveConfig"
  | "SaveMacros"
  | "AppendLog"
  | "SubmitText"
  | "SelectAudioFile"
  | "PlayTest";

export function callDesktop<T>(method: "Initialize"): Promise<T> {
  return Call.ByName(`main.DesktopService.${method}`) as Promise<T>;
}

export function invokeDesktop(
  method: Exclude<DesktopMethod, "Initialize">,
  ...args: Array<unknown>
): void {
  void Call.ByName(`main.DesktopService.${method}`, ...args).catch(
    (error: unknown) => console.error(`Wails call ${method} failed:`, error),
  );
}
