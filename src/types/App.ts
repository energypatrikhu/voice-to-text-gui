export interface App {
  appVersion: string;
  wailsVersion: string;
  startupDate: string;
  ready: boolean;
  mode: "development" | "production";
  interceptionDriverInstalled: boolean;
  interceptionActive: boolean;
}
