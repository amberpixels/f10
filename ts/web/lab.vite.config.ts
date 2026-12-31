import { fileURLToPath } from "node:url";
import { defineConfig } from "vite";

const here = (p: string) => fileURLToPath(new URL(p, import.meta.url));

// The lab page that `f10 lab` serves. Its root is a folder of its own,
// because a Vite app's root holds its index.html and web/ holds the client's.
export default defineConfig({
  root: here("lab"),
  publicDir: false,
  // Pierre reaches every Shiki grammar, both theme catalogs, Shiki's WASM
  // engine and its Highlights backend through lazy imports, each a chunk
  // every binary would embed. These keep it to what the lab runs.
  resolve: {
    alias: [
      { find: /^shiki\/langs$/, replacement: here("src/lab/langs.ts") },
      {
        find: /^(shiki\/wasm|@pierre\/highlights|@pierre\/highlights\/themes\/loader|@pierre\/theming\/themes)$/,
        replacement: here("src/lab/unused.ts"),
      },
    ],
  },
  build: {
    outDir: here("../../cli/internal/labui/dist/app"),
    emptyOutDir: true,
    target: "es2022",
    sourcemap: false,
    reportCompressedSize: false,
    // the entry chunk is mostly Pierre's two components, loaded once from localhost
    chunkSizeWarningLimit: 1000,
  },
});
