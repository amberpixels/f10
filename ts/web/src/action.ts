import { useState } from "preact/hooks";

import { refusal, type Refusal } from "./api";
import { refreshRuns } from "./store";

/**
 * useAction runs one call, and keeps its progress and its refusal. Its result
 * goes to report, which the card keeps: a finished action often leaves the
 * card's next read, so a result kept here would go with its button. run
 * answers whether the call was taken.
 */
export function useAction(report?: (done: string) => void) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<Refusal | null>(null);
  async function run(f: () => Promise<string>): Promise<boolean> {
    setBusy(true);
    setError(null);
    try {
      const said = await f();
      if (said) report?.(said);
      void refreshRuns();
      return true;
    } catch (e) {
      setError(refusal(e));
      return false;
    } finally {
      setBusy(false);
    }
  }
  return { busy, error, run };
}
