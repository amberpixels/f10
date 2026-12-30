import { fileURLToPath } from "node:url";
import { defineConfig } from "vite";

const here = (p: string) => fileURLToPath(new URL(p, import.meta.url));

const daemon = { target: process.env.F10_LIVE_DAEMON ?? "http://127.0.0.1:7411", changeOrigin: true };

// f10 web from this checkout's source over a daemon's data. The
// frame of a project's template comes from the daemon, whose policy isolates it.
export default defineConfig({
  root: here("."),
  publicDir: here("public"),
  server: {
    host: "127.0.0.1",
    strictPort: true,
    fs: { allow: [here("../..")] },
    proxy: { "^/(f10|agents)\\.v1\\.": daemon, "/frame.html": daemon, "^/assets/": daemon },
  },
});
