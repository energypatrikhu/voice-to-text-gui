import { UserConfig } from "vite";
import { sveltekit } from "@sveltejs/kit/vite";

const isDev = process.env.NODE_ENV === "dev";
const wailsPort = Number(process.env.WAILS_VITE_PORT ?? 9245);

const config: UserConfig = {
  plugins: [sveltekit()],
  server: {
    host: "127.0.0.1",
    port: Number.isFinite(wailsPort) ? wailsPort : 9245,
    strictPort: true,
  },
  build: {
    minify: !isDev ? "esbuild" : false,
  },
};

export default config;
