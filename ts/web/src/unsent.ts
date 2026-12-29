import { signal } from "@preact/signals";
import { useEffect, useId } from "preact/hooks";

import { guardMoves, navigate, route } from "./router";

const unsent = new Set<string>();

/** useUnsent says the part holds text a person typed and has not sent. */
export function useUnsent(on: boolean) {
  const id = useId();
  useEffect(() => {
    if (!on) return;
    unsent.add(id);
    return () => {
      unsent.delete(id);
    };
  }, [on]);
}

/** Where the person is headed, while they are asked whether to lose what they typed. */
export const leaving = signal("");

/** staysOn says an address is of the page that is up, with another agent's panel or none. That page keeps its text. */
function staysOn(to: string): boolean {
  const { path, q } = route.peek();
  const next = new URL(to, location.origin);
  const rest = (from: URLSearchParams) => [...from].filter(([k]) => k !== "a").sort().join("&");
  return next.pathname === path && rest(next.searchParams) === rest(q);
}

function mayLeave(to: string): boolean {
  if (unsent.size === 0 || staysOn(to)) return true;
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
