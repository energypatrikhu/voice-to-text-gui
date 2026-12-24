export interface KeyboardBackendStatus {
  virtualHIDDriverInstalled: boolean;
  virtualHIDActive: boolean;
  interceptionDriverInstalled: boolean;
  interceptionActive: boolean;
}

export interface App {
  appVersion: string;
  wailsVersion: string;
  startupDate: string;
  ready: boolean;
  mode: "development" | "production";
  keyboardBackendStatus: KeyboardBackendStatus;
}
