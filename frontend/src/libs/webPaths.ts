import type { Icon } from "#types/Mdi.js";

type WebPath = {
  href: string;
  title: "home" | "settings";
  enabled: boolean;
  external?: boolean;
  icon: Icon;
};

export const webPaths: WebPath[] = [
  { href: "/", title: "home", enabled: true, icon: "mdiHome" },
  { href: "/settings", title: "settings", enabled: true, icon: "mdiCog" },
];
