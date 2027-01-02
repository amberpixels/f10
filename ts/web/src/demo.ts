/**
 * inlineImages rewrites each relative image source in a demo report to the
 * URL resolve gives for it, so the report renders from memory: a frame
 * cannot send the device token, so it cannot load the files itself.
 * Absolute, data and blob sources stay as they are; a source resolve gives
 * no URL for loses it, so the frame does not try to load it.
 */
export async function inlineImages(
  html: string,
  resolve: (name: string) => Promise<string | null>,
  parallel = 4,
): Promise<string> {
  const doc = new DOMParser().parseFromString(html, "text/html");
  const imgs = Array.from(doc.querySelectorAll("img[src], source[srcset]"));
  // a few at a time, so a long report does not fire every read at once
  let next = 0;
  const worker = async () => {
    while (next < imgs.length) {
      const el = imgs[next++];
      const attr = el.tagName === "IMG" ? "src" : "srcset";
      const src = el.getAttribute(attr) ?? "";
      if (!isRelative(src)) continue;
      const url = await resolve(normalize(src));
      if (url) {
        el.setAttribute(attr, url);
      } else {
        el.removeAttribute(attr);
        el.setAttribute("alt", "image not shown");
      }
    }
  };
  await Promise.all(Array.from({ length: Math.max(1, parallel) }, worker));
  doc.querySelectorAll("script").forEach((s) => s.remove());
  return "<!doctype html>" + doc.documentElement.outerHTML;
}

export function isRelative(src: string): boolean {
  return src !== "" && !/^([a-z][a-z0-9+.-]*:|\/\/|\/|#)/i.test(src);
}

/** normalize is a relative source as a name inside the demo directory. */
export function normalize(src: string): string {
  const out: string[] = [];
  for (const part of decodeURIComponent(src.split(/[?#]/)[0]).split("/")) {
    if (part === "" || part === ".") continue;
    if (part === "..") out.pop();
    else out.push(part);
  }
  return out.join("/");
}

/**
 * firstPicture is the first image of a demo report: a name inside the demo
 * directory, or the image itself as a data URL. One on another site is none,
 * so that a list never asks that site for it.
 */
export function firstPicture(html: string): { name?: string; url?: string } | null {
  const src = new DOMParser().parseFromString(html, "text/html").querySelector("img[src]")?.getAttribute("src") ?? "";
  if (/^data:image\//i.test(src)) return { url: src };
  return isRelative(src) ? { name: normalize(src) } : null;
}

// what one report inlines, so a long report cannot exhaust a phone's tab
const maxInlined = 24 << 20;

export function dataURL(bytes: Uint8Array, type: string): string {
  let bin = "";
  for (let i = 0; i < bytes.length; i += 0x8000) {
    bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  }
  return `data:${type};base64,${btoa(bin)}`;
}

/**
 * reportHTML is a demo report ready for its sandboxed frame. Each image the
 * report names beside it is read through read and inlined as a data URL,
 * since the frame has no origin a blob URL would resolve in. name is the
 * report's name inside the demo directory.
 */
export async function reportHTML(
  html: string,
  name: string,
  read: (name: string) => Promise<{ content: Uint8Array; type: string }>,
): Promise<string> {
  const base = name.includes("/") ? name.slice(0, name.lastIndexOf("/") + 1) : "";
  let inlined = 0;
  return inlineImages(html, async (src) => {
    if (inlined >= maxInlined) return null;
    try {
      const img = await read(base + src);
      inlined += img.content.length;
      if (inlined > maxInlined) return null;
      return dataURL(img.content, img.type || "application/octet-stream");
    } catch {
      return null;
    }
  });
}
