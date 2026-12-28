import { signal } from "@preact/signals";
import { useEffect } from "preact/hooks";

import type { DashboardTheme } from "../../../gen/f10/v1/projects_pb";
import { route } from "../router";
import { following, project as current } from "../store";
import { dashboardOf, fileReader, loadDashboard, type ReadFile } from "./dashboard";

/** The colours of the stylesheet a project may set. */
export const TOKENS = ["bg", "surface", "text", "muted", "line", "accent", "accent-text", "ok", "bad", "warn"];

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
 * applyColors sets the theme's colours on el for the scheme in use and
 * clears the ones it does not set, so leaving a project leaves no colour.
 */
export function applyColors(el: HTMLElement, theme: DashboardTheme | undefined, dark: boolean) {
  const set = (dark ? theme?.dark : theme?.colors) ?? {};
  for (const t of TOKENS) {
    if (set[t]) el.style.setProperty(`--${t}`, set[t]);
    else el.style.removeProperty(`--${t}`);
  }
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

  // read when the project changes, and again when one of its pages is opened
  useEffect(() => {
    void loadDashboard(proj);
  }, [proj, path]);

  useEffect(() => {
    const el = document.documentElement;
    const scheme = typeof matchMedia === "function" ? matchMedia("(prefers-color-scheme: dark)") : null;
    const apply = () => applyColors(el, theme, !!scheme?.matches);
    apply();
    scheme?.addEventListener?.("change", apply);
    return () => {
      scheme?.removeEventListener?.("change", apply);
      applyColors(el, undefined, false);
    };
  }, [theme]);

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
