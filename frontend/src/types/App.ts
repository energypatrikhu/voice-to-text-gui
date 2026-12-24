export interface KeyboardBackendStatus {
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
