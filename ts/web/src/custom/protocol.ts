/**
 * What the built-in page and the frame of a project's template say to each
 * other, over a channel only the two hold. The frame has no origin and no
 * network, so everything it shows or changes crosses here.
 */

/** A file of the template: its bytes and what it is. */
export type FrameFile = { type: string; bytes: Uint8Array };

/** The page's colours by token, as drawn now: the project's where it set one, else the built-in. scheme is the set in use. */
export type FrameTheme = { colors: Record<string, string>; scheme: "light" | "dark" };

export type ToFrame =
  | {
      kind: "init";
      /** version is the version of data, which the template declared. */
      version: number;
      html: string;
      /** base is the template's own directory, which its relative names start from. */
      base: string;
      /** files are keyed by their path inside the web directory. */
      files: Record<string, FrameFile>;
      theme: FrameTheme;
      data: unknown;
    }
  | { kind: "data"; data: unknown }
  | { kind: "theme"; theme: FrameTheme }
  | { kind: "result"; id: number; ok: boolean; error?: string };

export type FromFrame =
  | { kind: "ready" }
  | { kind: "error"; message: string }
  | { kind: "height"; px: number }
  | { kind: "act"; id: number; name: string; args: unknown }
  | { kind: "open"; task: string }
  /** Cmd+K was pressed in the frame, whose keys do not reach the page. */
  | { kind: "find" };

/** The message that hands the frame its end of the channel. */
export const HANDSHAKE = "f10-frame-port";

/** The path the daemon serves the frame's document at. */
export const FRAME_PATH = "/frame.html";

/** isRelative says a source names a file beside the template. */
export function isRelative(src: string): boolean {
  return src !== "" && !/^([a-z][a-z0-9+.-]*:|\/\/|\/|#)/i.test(src);
}

/** normalize is a relative source as a name inside the web directory, "" when it leaves it. */
export function normalize(src: string, base = ""): string {
  const out: string[] = base ? base.split("/").filter(Boolean) : [];
  let raw = src.split(/[?#]/)[0];
  try {
    raw = decodeURIComponent(raw);
  } catch {
    return "";
  }
  for (const part of raw.split("/")) {
    if (part === "" || part === ".") continue;
    if (part === "..") {
      if (out.length === 0) return "";
      out.pop();
    } else out.push(part);
  }
  return out.join("/");
}

/** dirOf is the directory a file's own relative names start from. */
export function dirOf(name: string): string {
  return name.includes("/") ? name.slice(0, name.lastIndexOf("/")) : "";
}

const CSS_URL = /url\(\s*(['"]?)([^'")]+)\1\s*\)/g;

/** cssRefs are the relative files a stylesheet names with url(). */
export function cssRefs(css: string, base: string): string[] {
  const out: string[] = [];
  for (const m of css.matchAll(CSS_URL)) {
    const name = isRelative(m[2]) ? normalize(m[2], base) : "";
    if (name && !out.includes(name)) out.push(name);
  }
  return out;
}

/** cssWith rewrites each relative url() through resolve. One it gives nothing for is left as written. */
export function cssWith(css: string, base: string, resolve: (name: string) => string | undefined): string {
  return css.replace(CSS_URL, (whole, _q, src: string) => {
    const url = isRelative(src) ? resolve(normalize(src, base)) : undefined;
    return url ? `url("${url}")` : whole;
  });
}
