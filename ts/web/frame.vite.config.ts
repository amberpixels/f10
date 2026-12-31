import { fileURLToPath } from "node:url";
import { defineConfig } from "vite";

const here = (p: string) => fileURLToPath(new URL(p, import.meta.url));

// The script of the frame a project's template runs in. The frame has no
// origin, where a module is fetched across origins and refused, so this is
// one classic script beside the app's build, which it must not empty.
export default defineConfig({
  root: here("."),
  publicDir: false,
  build: {
    outDir: here("../../cli/internal/webui/dist/app"),
    emptyOutDir: false,
    target: "es2022",
    sourcemap: false,
    reportCompressedSize: false,
    lib: {
      entry: here("src/frame/main.ts"),
      formats: ["iife"],
      name: "f10frame",
      fileName: () => "frame.js",
    },
  },
});
