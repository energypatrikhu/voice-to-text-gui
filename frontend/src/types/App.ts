export interface KeyboardBackendStatus {
  interceptionDriverInstalled: boolean;
  interceptionActive: boolean;
  selectedBackend: "winapi" | "interception";
  activeBackend: "winapi" | "interception" | "";
  error?: string;
}

export interface NativeRuntimeDependencyUpdate {
  installedVersion: string;
  latestVersion?: string;
  updateAvailable: boolean;
  releaseUrl?: string;
  publishedAt?: string;
  error?: string;
}

export interface NativeRuntimeUpdateStatus {
  checking: boolean;
  checkedAt?: string;
  updateAvailable: boolean;
  whisper: NativeRuntimeDependencyUpdate;
  interception: NativeRuntimeDependencyUpdate;
  error?: string;
}

export interface App {
  appVersion: string;
  wailsVersion: string;
  startupDate: string;
  ready: boolean;
  mode: "development" | "production";
  keyboardBackendStatus: KeyboardBackendStatus;
  nativeRuntimeUpdates?: NativeRuntimeUpdateStatus;
}
