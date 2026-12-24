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
    chunkSizeWarningLimit: 100000,
    rollupOptions: {
      output: {
        manualChunks(id) {
          if (id.includes("node_modules")) {
            const parts = id.split("node_modules/");
            return parts[1].split("/")[0].toString();
          }
        },
      },
    },
  },
};

export default config;
