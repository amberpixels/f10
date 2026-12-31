import { signal } from "@preact/signals";
import { useId, useLayoutEffect } from "preact/hooks";

import { guardMoves, navigate, route } from "./router";

/** What a part would lose if it went now: typed text, the answer to a running call, or nothing. */
export type Held = "" | "text" | "answer";

const held = signal<ReadonlyMap<string, Held>>(new Map());
/** The parts that lie over the page. Any move closes them, even one that stays on the page. */
const over = new Set<string>();

/** useHeld says what the part would lose. isOver is set for a part over the page. */
export function useHeld(what: Held, isOver = false) {
  const id = useId();
  // in a layout effect, because Escape right after typing must find the text held
  useLayoutEffect(() => {
    set(id, what);
  }, [what]);
  useLayoutEffect(() => {
    if (isOver) over.add(id);
    return () => {
      over.delete(id);
      set(id, "");
    };
  }, []);
}

function set(id: string, what: Held) {
  if ((held.peek().get(id) ?? "") === what) return;
  const next = new Map(held.peek());
  if (what) next.set(id, what);
  else next.delete(id);
  held.value = next;
  // with nothing left to lose there is nothing left to ask
  if (next.size === 0) leaving.value = "";
}

/** useUnsent says the part holds text a person typed and has not sent. */
export function useUnsent(on: boolean) {
  useHeld(on ? "text" : "");
}

/** Where the person is headed, while they are asked whether to lose what they typed. */
export const leaving = signal("");

/** atStake is what a move would lose. A running call comes first: its text is on its way. */
export function atStake(): Held {
  const all = [...held.value.values()];
  return all.includes("answer") ? "answer" : (all[0] ?? "");
}

/** overPage says a part over the page would lose something. */
const overPage = () => [...over].some((id) => held.peek().has(id));

/** settingsOf is the Settings page an address is in, its project included. */
const settingsOf = (path: string) => /^\/[^/]+\/settings(?=\/|$)/.exec(path)?.[0] ?? "";

/** staysOn says an address is of the page that is up, with another agent's panel or none. That page keeps its text. */
function staysOn(to: string): boolean {
  const { path, q } = route.peek();
  const next = new URL(to, location.origin);
  // the sections of Settings are one page, which keeps what is typed in each
  const page = settingsOf(path);
  if (page && settingsOf(next.pathname) === page) return true;
  const rest = (from: URLSearchParams) => [...from].filter(([k]) => k !== "a").sort().join("&");
  return next.pathname === path && rest(next.searchParams) === rest(q);
}

/** mayLeave says whether a move may go on, and asks the person when it may not. */
export function mayLeave(to: string): boolean {
  if (held.peek().size === 0 || (staysOn(to) && !overPage())) return true;
  leaving.value = to;
  return false;
}

// links and the browser's Back ask too
guardMoves(mayLeave);
// a question about a page that is gone asks nothing
route.subscribe(() => {
  leaving.value = "";
});

/** leave goes to another page of the app, and asks first when typed text would be lost. */
export function leave(to: string) {
  if (mayLeave(to)) navigate(to);
}

/** leaveAnyway goes where the person was headed, and what they typed is lost. */
export function leaveAnyway() {
  const to = leaving.value;
  leaving.value = "";
  if (to) navigate(to);
}
