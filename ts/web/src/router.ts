import { batch, signal } from "@preact/signals";

export type Route = { path: string; q: URLSearchParams };

/** What the panel showed before the thing it shows now. */
export type Shown = { at: string; title: string };

/** What an entry of the history holds beside its address. It is in the entry, so a reload keeps it. */
type State = {
  /** The address of the page this one was reached from. */
  from: string;
  /** How many entries what is over the page has added since the page stood alone. */
  depth: number;
  /** What was over the page before, the first one opened first. */
  trail: Shown[];
};

/** The addresses gone through, the open one last, where they are kept apart from the browser's. Null where they are the browser's own. */
let kept: { at: string; state: State }[] | null = null;

const last = () => kept![kept!.length - 1];

function stateNow(): State {
  const s = (kept ? last().state : history.state) as Partial<State> | null;
  return {
    from: typeof s?.from === "string" ? s.from : "",
    depth: Number(s?.depth) || 0,
    trail: Array.isArray(s?.trail) ? s.trail.filter((x) => typeof x?.at === "string") : [],
  };
}

/** entry is a state as the browser holds it, with nothing said that is not so. */
function entry({ from, depth, trail }: State) {
  const e = { ...(from && { from }), ...(depth && { depth }), ...(trail.length && { trail }) };
  return Object.keys(e).length ? e : null;
}

/** What a new page is said to be reached from. The part that knows the pages sets it. */
let originOf: (here: string, to: string, was: string) => string = (here) => here;

export function onOrigin(f: typeof originOf) {
  originOf = f;
}

/** The project's part of a path. */
const first = (path: string) => path.split("/")[1] ?? "";

/** What names the thing over the page in its address. */
const OVER = "over";

/** split takes an address apart: the page's own, and the whole address of what is over it. */
function split(to: string): Route & { over: string } {
  const { pathname: path, search } = new URL(to, location.origin);
  const q = new URLSearchParams(search);
  const over = q.get(OVER) ?? "";
  q.delete(OVER);
  // the page's own project is left out
  return { path, q, over: over && here(over.startsWith("/") ? over : `/${first(path)}/${over}`) };
}

/** here is an address of this app as the browser reads it, "" for one of another site: "//host" is one too, and the panel links what it shows. */
function here(to: string): string {
  if (!URL.canParse(to, location.origin)) return "";
  const url = new URL(to, location.origin);
  return url.origin === location.origin ? url.pathname + url.search : "";
}

/** join is the address of a page with something over it, whose slashes stay readable. */
function join(page: string, over: string): string {
  if (!over) return page;
  const own = `/${first(page.split("?")[0])}/`;
  const value = encodeURIComponent(over.startsWith(own) ? over.slice(own.length) : over).replaceAll("%2F", "/");
  return `${page}${page.includes("?") ? "&" : "?"}${OVER}=${value}`;
}

const open = () => split(kept ? last().at : location.pathname + location.search);

const pageOf = ({ path, q }: Route) => (q.size ? `${path}?${q}` : path);

const { over: overFirst, ...page } = open();

/** route is the page that is up. What is over it is no part of it, so a page neither sees that nor draws again for it. */
export const route = signal<Route>(page);

/** over is the address of what is open over the page, "" for nothing. */
export const over = signal(overFirst);

/** trail is what the panel showed before it. */
export const trail = signal<Shown[]>(stateNow().trail);

/** The address of the page the open one was reached from, "" where none is known. */
export const cameFrom = signal(stateNow().from);

/** moved takes the open address over from the history. again tells the page of it even where its address is the same. */
function moved(again = false) {
  const { over: o, ...to } = open();
  const s = stateNow();
  batch(() => {
    cameFrom.value = s.from;
    trail.value = o ? s.trail : [];
    over.value = o;
    if (again || pageOf(to) !== pageNow()) route.value = to;
  });
}

/** fragment is the open address's own, with its #. */
export const fragment = () => (kept ? new URL(last().at, location.origin) : location).hash;

/** moves counts the times the person went to another address. A page that rewrites its own is no move, and neither is a thing opened over it. */
export const moves = signal(0);

type Guard = (to: string) => boolean;

/** Says whether a move may go on. The part that knows of unsent text sets it, and asks the person when it may not. */
let mayGo: Guard = () => true;

export function guardMoves(guard: Guard) {
  mayGo = guard;
}

/** What the panel has in it, from the first thing opened to the one shown. A thing keeps its key for as long as it is in. */
export const keysOf = (before: Shown[], at: string): string[] => (at ? [...before.map((s) => s.at), at].map((a, i) => `${i} ${a}`) : []);

type StepGuard = (left: string[], goOn: () => void) => boolean;

/** Says whether the panel may go to where only the things in left are in it. When it asks the person first, goOn is how to go there after all. */
let mayStep: StepGuard = () => true;

export function guardSteps(guard: StepGuard) {
  mayStep = guard;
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

/** The browser is on its way back to the page alone. */
let closing = false;
/** The next step was asked about already. */
let sure = false;

/** arrived says whether the person may be where the history now is, and goOn how to get there after a question. */
function arrived(to: string, state: State, goOn: () => void): boolean {
  const next = split(to);
  // a jump that was asked about once is not asked about again
  const asked = sure;
  sure = false;
  if (pageOf(next) !== pageNow()) return mayGo(to);
  return asked || mayStep(keysOf(state.trail, next.over), goOn);
}

addEventListener("popstate", () => {
  // the browser's own history is not this page's
  if (kept) return;
  const to = location.pathname + location.search;
  const next = split(to);
  const page = pageNow();
  const same = pageOf(next) === page;
  if (closing) {
    closing = false;
    // a history a refused move has bent can end on another entry
    if (!same) history.pushState(entry({ from: cameFrom.peek(), depth: 0, trail: [] }), "", page);
    else if (next.over) history.replaceState(entry({ ...stateNow(), depth: 0, trail: [] }), "", page);
    return moved();
  }
  const closed = backCloses();
  // a link to a place in the page that is up leaves nothing
  if (!closed && same && next.over === over.peek()) return;
  if (!closed && arrived(to, stateNow(), stepOver)) {
    moved();
    if (!same) moves.value++;
    return;
  }
  // the browser has moved already, so what is still up gets its address back, one entry over the one landed on
  const depth = over.peek() && same ? stateNow().depth + 1 : 0;
  history.pushState(entry({ from: cameFrom.peek(), depth, trail: trail.peek() }), "", join(page, over.peek()));
});

/** stepOver goes back one entry with nothing asked. */
function stepOver() {
  sure = true;
  back();
}

/** href builds an app link with its query, skipping empty values. */
export function href(path: string, q: Record<string, string | undefined> = {}): string {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(q)) if (v) p.set(k, v);
  const s = p.toString();
  return s ? `${path}?${s}` : path;
}

/** pageNow is the page that is up, as a link to it is written. */
export const pageNow = (): string => pageOf(route.peek());

/** put writes an address and its state into the history: over the open entry, or as a new one. */
function put(to: string, state: State, add = false) {
  if (kept) {
    if (!add) kept.pop();
    kept.push({ at: to, state });
  } else if (add) history.pushState(entry(state), "", to);
  else history.replaceState(entry(state), "", to);
}

/** The stylebook is a document of its own, built apart from the app. */
const inDesign = (path: string) => /^\/design(\/|$)/.test(path);

export function navigate(to: string) {
  // the page is up already, under what is over it
  if (over.peek() && pageOf(split(to)) === pageNow() && !split(to).over) return closeOver();
  if (!kept && inDesign(new URL(to, location.origin).pathname) !== inDesign(location.pathname)) return location.assign(to);
  put(to, { from: originOf(pageNow(), to, cameFrom.peek()), depth: 0, trail: [] }, true);
  moved(true);
  moves.value++;
  scrollTo(0, 0);
}

/** rename puts another address on the page that is up, with no entry in the history. What is over it stays. */
export function rename(to: string) {
  const { hash } = new URL(to, location.origin);
  const page = hash ? to.slice(0, -hash.length) : to;
  const [was, now] = [`/${first(route.peek().path)}/`, `/${first(page.split("?")[0])}/`];
  const o = over.peek();
  // the project's name changed, and what is over the page is of that project too
  const with_ = o.startsWith(was) ? now + o.slice(was.length) : o;
  put(join(page, with_) + hash, stateNow());
  const { over: _, ...next } = split(page);
  batch(() => {
    over.value = with_;
    route.value = next;
  });
}

/** openOver puts something over the page that is up, or in the place of what is there. title names what is there, for the way back to it. */
export function openOver(to: string, title = "") {
  const at = over.peek();
  const next = at ? [...trail.peek(), { at, title }] : [];
  put(join(pageNow(), to), { from: cameFrom.peek(), depth: at ? stateNow().depth + 1 : 1, trail: next }, true);
  moved();
}

/** renameOver puts another address on what is over the page, with no entry in the history. */
export function renameOver(to: string) {
  if (!over.peek()) return;
  put(join(pageNow(), to), stateNow());
  over.value = to;
}

/** Takes away what the panel held before anything was read in it. */
let whenClosed = () => {};

export function onClosed(f: () => void) {
  whenClosed = f;
}

/**
 * closeOver takes away what is over the page, and with it every entry it
 * added, so that Back does not bring it up again. One an address was opened
 * with has no entry to go back to, and the address is written anew.
 */
export function closeOver() {
  if (!over.peek()) return;
  whenClosed();
  const { depth, from } = stateNow();
  const page = pageNow();
  if (!depth) put(page, { from, depth: 0, trail: [] });
  else if (kept) {
    kept.splice(Math.max(1, kept.length - depth));
    if (split(last().at).over || pageOf(split(last().at)) !== page) put(page, { from, depth: 0, trail: [] });
  } else {
    closing = true;
    history.go(-depth);
    // what is over it goes at once, and not when the browser is there
    batch(() => {
      over.value = "";
      trail.value = [];
    });
    return;
  }
  moved();
}

/** back goes to the address before this one, as the browser's Back does. */
export function back() {
  if (!kept) return history.back();
  if (kept.length < 2 || backCloses()) return;
  const before = kept[kept.length - 2];
  const same = pageOf(split(before.at)) === pageNow();
  if (!arrived(before.at, before.state, stepOver)) return;
  kept.pop();
  moved();
  if (!same) moves.value++;
}

/** backOver goes back to what the panel showed before. */
export function backOver() {
  const before = trail.peek().at(-1);
  if (!before) return;
  if (stateNow().depth) return back();
  // it was reached by no entry of its own
  const left = trail.peek().slice(0, -1);
  const go = () => {
    put(join(pageNow(), before.at), { ...stateNow(), trail: left });
    moved();
  };
  if (mayStep(keysOf(left, before.at), go)) go();
}

/** keepApart opens the app at an address that lives in memory alone, so a sample of it leaves the browser's address and history as they are. */
export function keepApart(at: string) {
  kept = [{ at, state: { from: "", depth: 0, trail: [] } }];
  moved();
}

/** Opens a link over the page where that is its place, or drops one to what is up already. It says whether it did. */
let takes: (to: string, link: Element) => boolean = () => false;

export function onTake(f: typeof takes) {
  takes = f;
}

/** The link or key pressed last, until a key of the keyboard is. Safari gives neither the focus on a click. */
let hit: HTMLElement | null = null;
addEventListener("click", (e) => (hit = (e.target as Element | null)?.closest?.<HTMLElement>("a, button") ?? null), true);
addEventListener("keydown", () => (hit = null), true);

/** pressed is what the person used last: the link or the key that opens something now. */
export const pressed = (): HTMLElement | null => hit ?? (document.activeElement as HTMLElement | null);

/** onLink lets a plain <a> navigate inside the app, or open over the page. */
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
  if (takes(to, a)) return;
  if (mayGo(to)) navigate(to);
}
