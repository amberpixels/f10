import { signal } from "@preact/signals";

export type Route = { path: string; q: URLSearchParams };

function current(): Route {
  return { path: location.pathname, q: new URLSearchParams(location.search) };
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
let backCloses: () => boolean = () => false;

export function onBack(f: () => boolean) {
  backCloses = f;
}

addEventListener("popstate", () => {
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

export function navigate(to: string) {
  history.pushState(null, "", to);
  route.value = current();
  moves.value++;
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
  // a place in the page that is up: the browser goes there itself
  if (url.hash && url.pathname + url.search === location.pathname + location.search) return;
  e.preventDefault();
  const to = url.pathname + url.search;
  if (mayGo(to)) navigate(to);
}
