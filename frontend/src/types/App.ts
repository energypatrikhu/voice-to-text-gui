export interface KeyboardBackendStatus {
  interceptionDriverInstalled: boolean;
  interceptionActive: boolean;
  selectedBackend: "winapi" | "interception";
  activeBackend: "winapi" | "interception" | "";
  error?: string;
}


export interface App {
  appVersion: string;
  wailsVersion: string;
  startupDate: string;
  ready: boolean;
  mode: "development" | "production";
  keyboardBackendStatus: KeyboardBackendStatus;
}
