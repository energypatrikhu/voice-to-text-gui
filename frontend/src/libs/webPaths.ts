type WebPath = {
  href: string;
  title: "home" | "settings";
  enabled: boolean;
  external?: boolean;
  icon?: string;
};

export const webPaths: WebPath[] = [
  { href: "/", title: "home", enabled: true },
  { href: "/settings", title: "settings", enabled: true },
];
