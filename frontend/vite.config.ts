import adapter from "@sveltejs/adapter-static";
import { vitePreprocess } from "@sveltejs/vite-plugin-svelte";
import { sveltekit } from "@sveltejs/kit/vite";
import tailwindcss from "@tailwindcss/vite";
import { defineConfig } from "vite";

const isDev = process.env.NODE_ENV === "dev";
const wailsPort = Number(process.env.WAILS_VITE_PORT ?? 9245);

export default defineConfig({
  plugins: [
    tailwindcss(),
    sveltekit({
      adapter: adapter({
        pages: "../backend/frontend/dist",
        assets: "../backend/frontend/dist",
        fallback: "index.html",
      }),
      preprocess: vitePreprocess({ script: true }),
    }),
  ],
  server: {
    host: "127.0.0.1",
    port: Number.isFinite(wailsPort) ? wailsPort : 9245,
    strictPort: true,
  },
  build: {
    minify: !isDev,
  },
});
