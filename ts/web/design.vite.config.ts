import { readFileSync } from "node:fs";
import type { IncomingMessage } from "node:http";
import { fileURLToPath } from "node:url";
import { defineConfig } from "vite";

const here = (p: string) => fileURLToPath(new URL(p, import.meta.url));

/** The policy the daemon serves the stylebook under, read from its source so that the two cannot differ. */
function policy(): string {
  const go = readFileSync(here("../../cli/internal/webui/webui.go"), "utf8");
  const text = (name: string): string => {
    const said = new RegExp(`^const ${name} = ((?:"[^"]*"|\\w+|\\s|\\+)+)$`, "m").exec(go)?.[1] ?? "";
    return [...said.matchAll(/"([^"]*)"|(\w+)/g)].map((m) => m[1] ?? text(m[2])).join("");
  };
  const csp = text("designCSP");
  if (!csp.includes("default-src") || !csp.includes("connect-src")) throw new Error("design: no designCSP in cli/internal/webui/webui.go");
  return csp;
}

/** Every page of the stylebook is the one document, as the daemon serves it. */
const pages = {
  name: "stylebook-pages",
  // in braces: Vite calls whatever these return, and use() returns the server itself
  configureServer: (s: { middlewares: { use: (f: typeof toDesign) => void } }) => {
    s.middlewares.use(toDesign);
  },
  configurePreviewServer: (s: { middlewares: { use: (f: typeof toDesign) => void } }) => {
    s.middlewares.use(toDesign);
  },
};

function toDesign(req: IncomingMessage, _res: unknown, next: () => void) {
  if (/^\/design(\/[^.]*)?(\?|$)/.test(req.url ?? "")) req.url = "/design.html";
  next();
}

// The stylebook at /design, built apart from the app: a second entry of the
// app's build would split its one stylesheet and change the order of its rules.
// Its files land beside the app's, which it must not empty.
export default defineConfig({
  root: here("."),
  publicDir: false,
  plugins: [pages],
  server: { fs: { allow: [here("../..")] } },
  build: {
    outDir: here("../../cli/internal/webui/dist/app"),
    emptyOutDir: false,
    target: "es2022",
    sourcemap: false,
    reportCompressedSize: false,
    // the daemon's policy refuses a data: font, so no asset is inlined
    assetsInlineLimit: 0,
    // most of it is the app itself, loaded once from this machine
    chunkSizeWarningLimit: 1500,
    rollupOptions: { input: { design: here("design.html") } },
  },
  preview: { headers: { "Content-Security-Policy": policy() } },
});
