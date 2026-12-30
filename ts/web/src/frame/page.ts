import { isFind } from "../chord";
import { cssWith, dirOf, isRelative, normalize, type FrameFile, type FromFrame, type FrameTheme, type ToFrame } from "../custom/protocol";

/** What a template's scripts see as the global `f10`. */
export type TemplateApi = {
  /** version is the version of data, the one the template declared. */
  version: number;
  data: unknown;
  theme: FrameTheme;
  /** onData calls fn with each new copy of the data. */
  onData: (fn: (data: unknown) => void) => void;
  /** act asks the built-in page for one change, and rejects with the refusal. */
  act: (name: string, args?: unknown) => Promise<void>;
  /** open shows the built-in card of a task in the data. */
  open: (task: string) => void;
};

/** Refused is why the built-in page did not make a change. */
export class Refused extends Error {}

/** A Runner runs one of the template's scripts and resolves once it has. */
export type Runner = (doc: Document, name: string, file: FrameFile) => Promise<void>;

/** fromBlob runs a script from its bytes, at an address made inside the frame, where it resolves. */
export const fromBlob: Runner = (doc, name, file) =>
  new Promise((resolve, reject) => {
    const el = doc.createElement("script");
    el.src = URL.createObjectURL(new Blob([file.bytes as BlobPart], { type: "text/javascript" }));
    el.onload = () => resolve();
    el.onerror = () => reject(new Error(`${name} did not load`));
    doc.body.append(el);
  });

function setTheme(doc: Document, theme: FrameTheme) {
  const style = doc.documentElement.style;
  // a frame of another scheme than the page around it is given an opaque backdrop
  style.setProperty("color-scheme", theme.scheme);
  for (const [k, v] of Object.entries(theme.colors)) style.setProperty(`--${k}`, v);
}

/**
 * build draws the template in the frame's document. Its styles come first,
 * then its body and images, then its scripts in document order. It throws naming what the
 * template has that cannot run here, before any script runs.
 */
export async function build(doc: Document, m: Extract<ToFrame, { kind: "init" }>, run: Runner = fromBlob): Promise<void> {
  const parsed = new DOMParser().parseFromString(m.html, "text/html");
  const urls = new Map<string, string>();
  const url = (name: string): string | undefined => {
    const file = m.files[name];
    if (!file) return undefined;
    if (!urls.has(name)) urls.set(name, URL.createObjectURL(new Blob([file.bytes as BlobPart], { type: file.type })));
    return urls.get(name);
  };

  const scripts: string[] = [];
  for (const s of Array.from(parsed.querySelectorAll("script"))) {
    const src = s.getAttribute("src") ?? "";
    if (!src) throw new Error("the template has an inline script, which does not run here: move it to a file beside the template");
    if (s.getAttribute("type") === "module")
      throw new Error(`${src} is a module script, which does not run here: build it as a classic script`);
    const name = isRelative(src) ? normalize(src, m.base) : "";
    if (!name || !m.files[name]) throw new Error(`${src} is not a file beside the template`);
    scripts.push(name);
    s.remove();
  }

  for (const el of Array.from(parsed.head.children)) {
    if (el.tagName === "STYLE") {
      const style = doc.createElement("style");
      style.textContent = cssWith(el.textContent ?? "", m.base, url);
      doc.head.append(style);
    } else if (el.tagName === "LINK" && (el.getAttribute("rel") ?? "").toLowerCase() === "stylesheet") {
      const href = el.getAttribute("href") ?? "";
      const name = isRelative(href) ? normalize(href, m.base) : "";
      const file = name ? m.files[name] : undefined;
      if (!file) throw new Error(`${href} is not a file beside the template`);
      const style = doc.createElement("style");
      style.textContent = cssWith(new TextDecoder().decode(file.bytes), dirOf(name), url);
      doc.head.append(style);
    }
  }

  for (const a of Array.from(parsed.body.attributes)) doc.body.setAttribute(a.name, a.value);
  doc.body.replaceChildren(...Array.from(parsed.body.childNodes).map((n) => doc.importNode(n, true)));
  for (const img of Array.from(doc.body.querySelectorAll("img[src]"))) {
    const src = img.getAttribute("src") ?? "";
    if (!isRelative(src)) continue;
    const to = url(normalize(src, m.base));
    if (to) img.setAttribute("src", to);
    else img.removeAttribute("src");
  }

  for (const name of scripts) await run(doc, name, m.files[name]);
}

/**
 * contentHeight is how tall the template's content is. It is read off the
 * body, never the document. The document is at least as tall as the frame,
 * and the frame is as tall as the last height reported, so it could only grow.
 */
export function contentHeight(win: Window): number {
  const body = win.document.body;
  const margin = parseFloat(win.getComputedStyle(body).marginBottom) || 0;
  return Math.max(0, Math.ceil(body.getBoundingClientRect().bottom + win.scrollY + margin));
}

/**
 * start gives the template its global and returns what takes the built-in
 * page's messages. send carries the frame's own to it.
 */
export function start(win: Window, send: (m: FromFrame) => void, run: Runner = fromBlob): (m: ToFrame) => Promise<void> {
  const doc = win.document;
  const waiting = new Map<number, { resolve: () => void; reject: (e: Error) => void }>();
  const listeners: ((data: unknown) => void)[] = [];
  let seq = 0;

  const api: TemplateApi = {
    version: 0,
    data: null,
    theme: { colors: {}, scheme: "light" },
    onData: (fn) => {
      listeners.push(fn);
    },
    act: (name, args) =>
      new Promise<void>((resolve, reject) => {
        const id = ++seq;
        waiting.set(id, { resolve, reject });
        send({ kind: "act", id, name: String(name), args });
      }),
    open: (task) => send({ kind: "open", task: String(task) }),
  };
  (win as unknown as { f10: TemplateApi }).f10 = api;

  const failed = (e: unknown) => send({ kind: "error", message: e instanceof Error ? e.message : String(e) });
  win.addEventListener("error", (e) => failed((e as ErrorEvent).error ?? (e as ErrorEvent).message ?? "a script failed"));
  win.addEventListener("unhandledrejection", (e) => {
    // a refusal the template did not catch is the person's to read, not a broken page
    const reason = (e as PromiseRejectionEvent).reason;
    if (!(reason instanceof Refused)) failed(reason);
  });

  // on the window, so that a template that takes the press comes first
  win.addEventListener("keydown", (e) => {
    if (e.defaultPrevented || e.repeat || !isFind(e)) return;
    e.preventDefault();
    send({ kind: "find" });
  });

  return async (m) => {
    switch (m.kind) {
      case "result": {
        const w = waiting.get(m.id);
        waiting.delete(m.id);
        if (m.ok) w?.resolve();
        else w?.reject(new Refused(m.error || "refused"));
        return;
      }
      case "data":
        api.data = m.data;
        for (const fn of listeners) {
          try {
            fn(m.data);
          } catch (e) {
            failed(e);
          }
        }
        return;
      case "theme":
        api.theme = m.theme;
        setTheme(doc, m.theme);
        return;
      case "init":
        api.version = m.version;
        api.data = m.data;
        api.theme = m.theme;
        try {
          setTheme(doc, m.theme);
          await build(doc, m, run);
        } catch (e) {
          failed(e);
          return;
        }
        const height = () => send({ kind: "height", px: contentHeight(win) });
        if (typeof ResizeObserver !== "undefined") new ResizeObserver(height).observe(doc.body);
        height();
        send({ kind: "ready" });
    }
  };
}
