import { signal } from "@preact/signals";

export type Route = { path: string; q: URLSearchParams };

/** The addresses gone through, the open one last, where they are kept apart from the browser's. Null where they are the browser's own. */
let kept: string[] | null = null;

/** The page of Now was Today at /day, and with a date in d a past one. Saved links hold that address. */
const OLD_NOW = "/day";

function current(): Route {
  const { pathname, search, hash } = kept ? new URL(kept[kept.length - 1], location.origin) : location;
  const q = new URLSearchParams(search);
  if (pathname !== OLD_NOW) return { path: pathname, q };
  const path = q.get("d") ? "/finished" : "/now";
  const to = path + search + hash;
  // in place of the old one, so Back does not come here again
  if (kept) kept[kept.length - 1] = to;
  else history.replaceState(null, "", to);
  return { path, q };
}

export const route = signal<Route>(current());

/** moves counts the times the person went to another address. A page that rewrites its own is no move. */
export const moves = signal(0);

type Guard = (to: string) => boolean;

/** Says whether a move may go on. The part that knows of unsent text sets it, and asks the person when it may not. */
let mayGo: Guard = () => true;

export function guardMoves(guard: Guard) {
  mayGo = guard;
}

/** Closes what lies over the page on the browser's Back, and says whether there was anything. The page then stays. */
const overlays = new Set<() => boolean>();
const backCloses = () => [...overlays].some((close) => close());

/** onBack adds one that lies over the page. What it returns takes it away again. */
export function onBack(f: () => boolean): () => void {
  overlays.add(f);
  return () => void overlays.delete(f);
}

addEventListener("popstate", () => {
  // the browser's own history is not this page's
  if (kept) return;
  const to = location.pathname + location.search;
  const { path, q } = route.peek();
  const here = q.size ? `${path}?${q}` : path;
  const closed = backCloses();
  // a link to a place in the page that is up leaves nothing
  if (!closed && path === location.pathname && `${q}` === `${new URLSearchParams(location.search)}`) return;
  if (!closed && mayGo(to)) {
    route.value = current();
    moves.value++;
  }
  // the browser has moved already, so the page still up gets its address back
  else history.pushState(null, "", here);
});

/** href builds an app link with its query, skipping empty values. */
export function href(path: string, q: Record<string, string | undefined> = {}): string {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(q)) if (v) p.set(k, v);
  const s = p.toString();
  return s ? `${path}?${s}` : path;
}

/** The stylebook is a document of its own, built apart from the app. */
const inDesign = (path: string) => /^\/design(\/|$)/.test(path);

export function navigate(to: string) {
  if (kept) kept.push(to);
  else if (inDesign(new URL(to, location.origin).pathname) !== inDesign(location.pathname)) return location.assign(to);
  else history.pushState(null, "", to);
  route.value = current();
  moves.value++;
  scrollTo(0, 0);
}

/** rename puts another address on the page that is up, with no entry in the history. */
export function rename(to: string) {
  if (kept) kept[kept.length - 1] = to;
  else history.replaceState(null, "", to);
  route.value = current();
}

/** back goes to the address before this one, as the browser's Back does. */
export function back() {
  if (!kept) return history.back();
  if (kept.length < 2 || backCloses() || !mayGo(kept[kept.length - 2])) return;
  kept.pop();
  route.value = current();
  moves.value++;
}

/** keepApart opens the app at an address that lives in memory alone, so a sample of it leaves the browser's address and history as they are. */
export function keepApart(at: string) {
  kept = [at];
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
  // a place in the page that is up: the browser goes there itself
  const { path, q } = route.peek();
  if (url.hash && url.pathname === path && `${url.searchParams}` === `${q}`) {
    if (!kept) return;
    e.preventDefault();
    document.getElementById(url.hash.slice(1))?.scrollIntoView();
    return;
  }
  e.preventDefault();
  const to = url.pathname + url.search;
  if (mayGo(to)) navigate(to);
}
