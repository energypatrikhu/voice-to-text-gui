import { Call, Events } from "@wailsio/runtime";

type ElectronPayload = {
  event: string;
  data: any;
};

declare global {
  interface Window {
    electron: {
      send: (channel: string, data: ElectronPayload) => void;
      sendSync: (channel: string, data: ElectronPayload) => void;
      receive: (
        channel: string,
        callback: (payload: ElectronPayload) => void,
      ) => void;
      getVersion: () => string;
    };
  }
}

let installed = false;

export function installWailsElectronBridge(): void {
  if (installed) return;
  installed = true;

  window.electron = {
    send(channel, data) {
      void Call.ByName("main.DesktopService.Handle", channel, data).catch(
        (error: unknown) => console.error("Wails service call failed:", error),
      );
    },
    // The existing frontend does not use sendSync. This compatibility shim
    // remains asynchronous; new frontend code should use Go bindings directly.
    sendSync(channel, data) {
      void Call.ByName("main.DesktopService.Handle", channel, data).catch(
        (error: unknown) => console.error("Wails service call failed:", error),
      );
    },
    receive(channel, callback) {
      Events.On(channel, (event) => {
        callback(event.data as ElectronPayload);
      });
    },
    getVersion() {
      return "Wails 3.1.0";
    },
  };
}
