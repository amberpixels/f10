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

function mayLeave(to: string): boolean {
  if (unsent.size === 0) return true;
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
