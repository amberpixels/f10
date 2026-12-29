import { signal } from "@preact/signals";
import { useEffect, useId } from "preact/hooks";

import { navigate } from "./router";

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

/** leave goes to another page of the app, and asks first when typed text would be lost. */
export function leave(to: string) {
  if (unsent.size > 0) leaving.value = to;
  else navigate(to);
}

/** leaveAnyway goes where the person was headed, and what they typed is lost. */
export function leaveAnyway() {
  const to = leaving.value;
  leaving.value = "";
  if (to) navigate(to);
}
