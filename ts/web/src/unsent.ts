import { signal } from "@preact/signals";
import { useId, useLayoutEffect } from "preact/hooks";

import { guardMoves, navigate, route } from "./router";

/** What a part would lose if it went now: typed text, the answer to a running call, or nothing. */
export type Held = "" | "text" | "answer";

const held = signal<ReadonlyMap<string, Held>>(new Map());

/** useHeld says what the part would lose. */
export function useHeld(what: Held) {
  const id = useId();
  // before the next key is read: Escape right after typing must find the text held
  useLayoutEffect(() => {
    set(id, what);
  }, [what]);
  useLayoutEffect(() => () => set(id, ""), []);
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

function mayLeave(to: string): boolean {
  if (held.peek().size === 0) return true;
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
