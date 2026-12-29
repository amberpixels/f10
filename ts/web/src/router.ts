import { signal } from "@preact/signals";

export type Route = { path: string; q: URLSearchParams };

function current(): Route {
  return { path: location.pathname, q: new URLSearchParams(location.search) };
}

export const route = signal<Route>(current());

addEventListener("popstate", () => {
  route.value = current();
});

/** href builds an app link with its query, skipping empty values. */
export function href(path: string, q: Record<string, string | undefined> = {}): string {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(q)) if (v) p.set(k, v);
  const s = p.toString();
  return s ? `${path}?${s}` : path;
}

export function navigate(to: string) {
  history.pushState(null, "", to);
  route.value = current();
  scrollTo(0, 0);
}

/** rename puts another address on the page that is up, with no entry in the history. */
export function rename(to: string) {
  history.replaceState(null, "", to);
  route.value = current();
}

/** projectIn is the project an address names. A link made before the pages shared one name for it says root. */
export function projectIn(q: URLSearchParams): string {
  return q.get("p") || q.get("root") || "";
}

/** onLink lets a plain <a> navigate inside the app. */
export function onLink(e: MouseEvent) {
  if (e.defaultPrevented) return;
  const a = (e.target as Element).closest("a");
  if (!a || a.target || e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
  const url = new URL(a.href);
  if (url.origin !== location.origin) return;
  e.preventDefault();
  navigate(url.pathname + url.search);
}
