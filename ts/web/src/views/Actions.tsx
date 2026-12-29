import type { Refusal } from "../api";

/** Refused draws a refusal: what is wrong, then what fixes it. */
export function Refused({ error }: { error: Refusal | null }) {
  if (!error) return null;
  return (
    <div class="refused">
      <p class="error">{error.reason}</p>
      {error.fix && <p class="small">Fix: {error.fix}</p>}
    </div>
  );
}
