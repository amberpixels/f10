import { fileURLToPath } from "node:url";
import { defineConfig } from "vitest/config";

const here = (p: string) => fileURLToPath(new URL(p, import.meta.url));

// The build lands in the Go tree, which embeds it into the daemon.
export default defineConfig({
  root: here("."),
  publicDir: here("public"),
  // the design's tokens are read from docs/, and the packages from ts/
  server: { fs: { allow: [here("../..")] } },
  build: {
    outDir: here("../../cli/internal/webui/dist/app"),
    emptyOutDir: true,
    target: "es2022",
    sourcemap: false,
    reportCompressedSize: false,
    // the daemon's policy refuses a data: font, so no asset is inlined
    assetsInlineLimit: 0,
  },
  test: {
    environment: "happy-dom",
    // a test that waits for the page takes several times as long on a busy machine
    testTimeout: 20_000,
    // a template's stylesheet and its frame are never loaded under test
    environmentOptions: { happyDOM: { settings: { handleDisabledFileLoadingAsSuccess: true } } },
    // the stylebook reads the sheets as text. Any other sheet stays empty under test
    css: { include: [/\.css\?raw$/] },
    include: ["src/**/*.test.{ts,tsx}"],
  },
});
