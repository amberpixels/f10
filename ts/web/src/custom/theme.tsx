import { signal } from "@preact/signals";
import { useEffect } from "preact/hooks";

import type { DashboardTheme } from "../../../gen/f10/v1/projects_pb";
import { route } from "../router";
import { scheme } from "../scheme";
import { following, project as current } from "../store";
import { contrast, mix } from "./contrast";
import { dashboardOf, fileReader, loadDashboard, type ReadFile } from "./dashboard";

/** The colours of the stylesheet a project may set, in the design's order. */
export const TOKENS = [
  "frame",
  "frame-text",
  "bg",
  "surface",
  "stripe",
  "raised",
  "text",
  "muted",
  "line",
  "line-strong",
  "accent",
  "accent-text",
  "agent",
  "ok",
  "warn",
  "bad",
  "merged",
  "focus",
];

/** The colours words are drawn in, which have to read on a project's own ground. */
const WORDS = ["muted", "agent", "ok", "warn", "bad", "merged", "focus"];

/** Those of WORDS a theme written before the design could not name. */
const UNNAMED = ["agent", "merged", "focus"];

/** What text has to reach on its ground. */
const READABLE = 4.5;

/** Counts each time the theme's colours were put on the page, so a reader of the drawn colours knows to read again. */
export const drawn = signal(0);

/** The places a project's font goes, each a custom property the stylesheet reads. */
export const FONT_ROLES = ["body", "heading", "mono"];

/** The pages that belong to one project, which take its theme. The others span projects and keep the built-in look. */
const PROJECT_PAGES = ["/project", "/day", "/board", "/task", "/demo", "/artifact"];

/** The project's logo as an address of this page's own, "" for none. */
export const logo = signal("");

/**
 * themedProject is the project whose theme the open page takes, "" for a
 * page with none. It is the one the page says it shows, else the address's,
 * else the stored pick.
 */
export function themedProject(path: string, q: URLSearchParams, picked: string, landing: string, shown = ""): string {
  const here = path === "/" ? landing : path;
  if (!PROJECT_PAGES.includes(here)) return "";
  return shown || q.get("p") || q.get("root") || picked;
}

/**
 * fillIn is the colours a project's set leaves out and the built-in ones
 * would not fit, so a theme that names few colours still reads. builtin
 * gives the stylesheet's own value of a token.
 */
export function fillIn(set: Record<string, string>, builtin: (token: string) => string, dark: boolean): Record<string, string> {
  const out: Record<string, string> = {};

  if (set.accent && !set["accent-text"]) {
    const own = contrast(builtin("accent-text"), set.accent);
    const white = contrast("#ffffff", set.accent);
    // an accent that cannot be measured keeps white in light, which such themes were written against
    if (own === undefined || white === undefined ? !dark : white > own) out["accent-text"] = "#ffffff";
  }

  if (!set.bg && !set.surface && !set.text) return out;
  const intoSurface = (share: number) => `color-mix(in srgb, var(--text) ${share}%, var(--surface))`;
  out.stripe = intoSurface(6);
  out.raised = intoSurface(14);
  out.line = intoSurface(20);
  out["line-strong"] = intoSurface(60);
  const text = set.text || builtin("text");
  const grounds = ["surface", "bg"].map((t) => set[t] || builtin(t));
  for (const t of WORDS) {
    const own = builtin(t);
    if (!own) continue;
    if ([own, text, ...grounds].some((c) => contrast(c, c) === undefined)) {
      // nothing can be measured: only the names the theme never saw are changed
      if (UNNAMED.includes(t)) out[t] = `color-mix(in srgb, ${own} 50%, var(--text))`;
      continue;
    }
    // as much of the built-in hue as still reads on both grounds, down to the text itself
    let share = 100;
    while (share > 0 && grounds.some((g) => contrast(mix(own, text, share)!, g)! < READABLE)) share -= 10;
    if (share < 100) out[t] = mix(own, text, share)!;
  }
  return out;
}

/**
 * applyColors sets the theme's colours on el for the scheme in use, with
 * what fillIn adds, and clears the rest, so leaving a project leaves no colour.
 */
export function applyColors(el: HTMLElement, theme: DashboardTheme | undefined, dark: boolean) {
  for (const t of TOKENS) el.style.removeProperty(`--${t}`);
  const set = (dark ? theme?.dark : theme?.colors) ?? {};
  if (Object.keys(set).length === 0) return;
  // read with this element's own colours off, so the values are the stylesheet's
  const sheet = getComputedStyle(el);
  const all = { ...fillIn(set, (t) => sheet.getPropertyValue(`--${t}`).trim(), dark), ...set };
  for (const t of TOKENS) if (all[t]) el.style.setProperty(`--${t}`, all[t]);
}

const family = (role: string) => `f10-${role}`;

/**
 * loadFonts registers each declared font from its bytes, which loads
 * nothing by address, and points the role's custom property at it. It
 * returns what undoes it.
 */
export async function loadFonts(el: HTMLElement, fonts: Record<string, string>, read: ReadFile): Promise<() => void> {
  const added: FontFace[] = [];
  const roles: string[] = [];
  if (typeof FontFace !== "undefined") {
    for (const role of FONT_ROLES) {
      if (!fonts[role]) continue;
      try {
        const file = await read(fonts[role]);
        const face = await new FontFace(family(role), file.bytes as BufferSource).load();
        document.fonts.add(face);
        added.push(face);
        el.style.setProperty(`--font-${role}`, `"${family(role)}"`);
        roles.push(role);
      } catch {
        // the built-in font stays for this role
      }
    }
  }
  return () => {
    for (const f of added) document.fonts.delete(f);
    for (const r of roles) el.style.removeProperty(`--font-${r}`);
  };
}

/**
 * Theme applies the open project's theme to the page and takes it off on a
 * page with no project. It draws nothing.
 */
export function Theme({ landing }: { landing: string }) {
  const { path, q } = route.value;
  // the page says which project it shows: the address may name none, and a pick is stored late
  const proj = themedProject(path, q, current.value, landing, following.value);
  const theme = proj ? dashboardOf(proj)?.theme : undefined;
  const dark = scheme.value === "dark";

  // read when the project changes, and again when one of its pages is opened
  useEffect(() => {
    void loadDashboard(proj);
  }, [proj, path]);

  useEffect(() => {
    const el = document.documentElement;
    applyColors(el, theme, dark);
    drawn.value = drawn.peek() + 1;
    return () => applyColors(el, undefined, false);
  }, [theme, dark]);

  const fonts = JSON.stringify(theme?.fonts ?? {});
  const logoName = theme?.logo ?? "";
  useEffect(() => {
    if (!proj) return;
    let gone = false;
    let undo = () => {};
    const read = fileReader(proj);
    void loadFonts(document.documentElement, JSON.parse(fonts) as Record<string, string>, read).then((u) => {
      if (gone) u();
      else undo = u;
    });
    let url = "";
    if (logoName) {
      read(logoName)
        .then((f) => {
          if (gone) return;
          url = URL.createObjectURL(new Blob([f.bytes as BlobPart], { type: f.type }));
          logo.value = url;
        })
        .catch(() => {
          // the brand's text stays
        });
    }
    return () => {
      gone = true;
      undo();
      logo.value = "";
      if (url) URL.revokeObjectURL(url);
    };
  }, [proj, fonts, logoName]);

  return null;
}

/** problems are the declared values the project's dashboard did not use. */
export function problems(project: string): string[] {
  return dashboardOf(project)?.problems ?? [];
}
