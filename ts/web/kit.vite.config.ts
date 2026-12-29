import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { defineConfig } from "vite";

const here = (p: string) => fileURLToPath(new URL(p, import.meta.url));

/** The policy the daemon serves the client under, read from its source so that the two cannot differ. */
function policy(): string {
  const go = readFileSync(here("../../cli/internal/webui/webui.go"), "utf8");
  const text = /^const csp = ((?:"[^"]*"|\s|\+)+)$/m.exec(go)?.[1];
  const csp = [...(text ?? "").matchAll(/"([^"]*)"/g)].map((m) => m[1]).join("");
  if (!csp.includes("default-src")) throw new Error("kit: no csp in cli/internal/webui/webui.go");
  return csp;
}

// The gallery of the controls. `just web::kit` builds it to a temporary folder
// and previews that: the dev server's inline scripts would not pass the policy.
export default defineConfig({
  root: here("kit"),
  publicDir: false,
  build: { target: "es2022", assetsInlineLimit: 0, reportCompressedSize: false },
  preview: { headers: { "Content-Security-Policy": policy() } },
});
