import { signal } from "@preact/signals";

export type Route = { path: string; q: URLSearchParams };

/** One address gone through, and the one the person came to it from. */
type Entry = { at: string; from: string };

/** The addresses gone through, the open one last, where they are kept apart from the browser's. Null where they are the browser's own. */
let kept: Entry[] | null = null;

const last = () => kept![kept!.length - 1];

/** The address of the page the open one was reached from, "" where none is known. It is in the history's entry, so a reload keeps it. */
export const cameFrom = signal(fromEntry());

function fromEntry(): string {
  if (kept) return last().from;
  const from = (history.state as { from?: unknown } | null)?.from;
  return typeof from === "string" ? from : "";
}

const entry = (from: string) => (from ? { from } : null);

/** What a new page is said to be reached from. The part that knows the pages sets it. */
let originOf: (here: string, to: string, was: string) => string = (here) => here;

export function onOrigin(f: typeof originOf) {
  originOf = f;
}

function current(): Route {
  const { pathname, search } = kept ? new URL(last().at, location.origin) : location;
  return { path: pathname, q: new URLSearchParams(search) };
}

/** moved takes the open address over from the history. */
function moved() {
  cameFrom.value = fromEntry();
  route.value = current();
}

/** fragment is the open address's own, with its #. */
export const fragment = () => (kept ? new URL(last().at, location.origin) : location).hash;

export const route = signal<Route>(current());

/** moves counts the times the person went to another address. A page that rewrites its own is no move. */
export const moves = signal(0);

type Guard = (to: string) => boolean;

/** Says whether a move may go on. The part that knows of unsent text sets it, and asks the person when it may not. */
let mayGo: Guard = () => true;

export function guardMoves(guard: Guard) {
  mayGo = guard;
}

/** What lies over the page, the topmost first. */
const layers: (() => boolean)[] = [];

/**
 * onBack adds a layer over the page, which the browser's Back closes. f says
 * whether it was open, and the page then stays. The one added last is asked
 * first, so a layer is added as it opens. What onBack returns takes it away again.
 */
export function onBack(f: () => boolean): () => void {
  layers.unshift(f);
  return () => {
    const at = layers.indexOf(f);
    if (at >= 0) layers.splice(at, 1);
  };
}

const backCloses = () => layers.some((close) => close());

addEventListener("popstate", () => {
  // the browser's own history is not this page's
  if (kept) return;
  const to = location.pathname + location.search;
  const { path, q } = route.peek();
  const here = address();
  const closed = backCloses();
  // a link to a place in the page that is up leaves nothing
  if (!closed && path === location.pathname && `${q}` === `${new URLSearchParams(location.search)}`) return;
  if (!closed && mayGo(to)) {
    moved();
    moves.value++;
  }
  // the browser has moved already, so the page still up gets its address back, and where it was reached from
  else history.pushState(entry(cameFrom.peek()), "", here);
});

/** href builds an app link with its query, skipping empty values. */
export function href(path: string, q: Record<string, string | undefined> = {}): string {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(q)) if (v) p.set(k, v);
  const s = p.toString();
  return s ? `${path}?${s}` : path;
}

/** address is the open one, as a link to it is written. */
function address(): string {
  const { path, q } = route.peek();
  return q.size ? `${path}?${q}` : path;
}

/** The stylebook is a document of its own, built apart from the app. */
const inDesign = (path: string) => /^\/design(\/|$)/.test(path);

export function navigate(to: string) {
  const from = originOf(address(), to, cameFrom.peek());
  if (kept) kept.push({ at: to, from });
  else if (inDesign(new URL(to, location.origin).pathname) !== inDesign(location.pathname)) return location.assign(to);
  else history.pushState(entry(from), "", to);
  moved();
  moves.value++;
  scrollTo(0, 0);
}

/** rename puts another address on the page that is up, with no entry in the history. */
export function rename(to: string) {
  if (kept) last().at = to;
  else history.replaceState(entry(cameFrom.peek()), "", to);
  route.value = current();
}

/** back goes to the address before this one, as the browser's Back does. */
export function back() {
  if (!kept) return history.back();
  if (kept.length < 2 || backCloses() || !mayGo(kept[kept.length - 2].at)) return;
  kept.pop();
  moved();
  moves.value++;
}

/** keepApart opens the app at an address that lives in memory alone, so a sample of it leaves the browser's address and history as they are. */
export function keepApart(at: string) {
  kept = [{ at, from: "" }];
  moved();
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
