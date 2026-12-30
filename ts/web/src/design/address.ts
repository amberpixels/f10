import { href, type Route } from "../router";

export const ROOT = "/design";

/** How a page is looked at. The address holds all of it, so a link shows what the sender saw. */
export type View = {
  /** The page as "section/page", "" for the first. */
  page: string;
  /** "" is the system's own. */
  theme: "" | "light" | "dark" | "both";
  phone: boolean;
  /** The one sample shown, by its name. */
  sample: string;
  /** The token to go to on its page. */
  at: string;
  /** Drawn in a frame of the page around it: the content alone. */
  bare: boolean;
};

const THEMES = ["light", "dark", "both"];

export function viewOf({ path, q }: Route): View {
  const theme = q.get("theme") ?? "";
  return {
    page: path.slice(ROOT.length).replace(/^\/+|\/+$/g, ""),
    theme: (THEMES.includes(theme) ? theme : "") as View["theme"],
    phone: q.get("width") === "phone",
    sample: q.get("sample") ?? "",
    at: q.get("at") ?? "",
    bare: q.get("bare") === "1",
  };
}

export function addressOf(v: View): string {
  return href(v.page ? `${ROOT}/${v.page}` : ROOT, {
    theme: v.theme,
    width: v.phone ? "phone" : "",
    sample: v.sample,
    at: v.at,
    bare: v.bare ? "1" : "",
  });
}

export const inDesign = (path: string) => path === ROOT || path.startsWith(`${ROOT}/`);
