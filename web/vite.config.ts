import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { svelte } from "@sveltejs/vite-plugin-svelte";
import type { Plugin } from "vite";
import { defineConfig } from "vitest/config";
import { tokensCSS } from "./src/design/tokens.ts";

const tokensFile = fileURLToPath(new URL("./src/design/tokens.json", import.meta.url));

// virtual:tokens.css is tokens.json as CSS custom properties, generated on every build.
function tokens(): Plugin {
  const id = "virtual:tokens.css";
  return {
    name: "fluyo-tokens",
    resolveId: (source) => (source === id ? "\0" + id : undefined),
    load(source) {
      if (source !== "\0" + id) return;
      this.addWatchFile(tokensFile);
      return tokensCSS(JSON.parse(readFileSync(tokensFile, "utf8")));
    },
  };
}

export default defineConfig({
  plugins: [tokens(), svelte()],
  // fluyo serve answers /api and /auth; `npm run dev` sends them to one on port 8080.
  server: {
    proxy: { "/api": "http://127.0.0.1:8080", "/auth": "http://127.0.0.1:8080", "/signature": "http://127.0.0.1:8080" },
  },
  // The Go package internal/web embeds the build.
  build: { target: "es2022", outDir: "../internal/web/dist", emptyOutDir: true },
  test: { include: ["src/**/*.test.ts", "scripts/**/*.test.js"] },
});
