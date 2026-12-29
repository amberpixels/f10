import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it, vi } from "vitest";

const source = readFileSync(join(import.meta.dirname, "../public/sw.js"), "utf8");
const ORIGIN = "http://127.0.0.1:7411";

/** tap runs the worker's answer to a tapped notification over the windows given. */
async function tap(target: string, ...urls: string[]) {
  const wins = urls.map((u) => ({ url: ORIGIN + u, focus: vi.fn(), postMessage: vi.fn(), navigate: vi.fn() }));
  const openWindow = vi.fn();
  const on: Record<string, (e: unknown) => void> = {};
  const self = {
    addEventListener: (kind: string, f: (e: unknown) => void) => (on[kind] = f),
    location: { origin: ORIGIN },
    clients: { matchAll: async () => wins, openWindow },
  };
  new Function("self", "caches", source)(self, {});
  let done: Promise<unknown> = Promise.resolve();
  on.notificationclick({ notification: { close: () => {}, data: { url: target } }, waitUntil: (p: Promise<unknown>) => (done = p) });
  await done;
  // a reload would lose an answer half written there
  for (const w of wins) expect(w.navigate).not.toHaveBeenCalled();
  return { wins, openWindow };
}

describe("a tapped notification", () => {
  const target = "/inbox?p=github.com%2Facme%2Fwidgets";

  it("brings forward the project's inbox as it is", async () => {
    const { wins, openWindow } = await tap(target, "/day?p=github.com%2Facme%2Fwidgets", target);
    expect(wins[1].focus).toHaveBeenCalled();
    expect(wins[1].postMessage).not.toHaveBeenCalled();
    expect(wins[0].focus).not.toHaveBeenCalled();
    expect(openWindow).not.toHaveBeenCalled();
  });

  it("sends another page of the project there, one opened by its checkout's path included", async () => {
    const { wins } = await tap(target, "/task?p=%2Fcode%2Fwidgets.FT-2-x&t=FT-2");
    expect(wins[0].postMessage).toHaveBeenCalledWith({ open: target });
    expect(wins[0].focus).toHaveBeenCalled();
  });

  it("opens a window of its own beside another project's", async () => {
    const { wins, openWindow } = await tap(target, "/inbox?p=github.com%2Fnorth%2Fwidgets", "/frame");
    expect(openWindow).toHaveBeenCalledWith(target);
    for (const w of wins) expect(w.focus).not.toHaveBeenCalled();
  });
});
