import type { ComponentChildren } from "preact";
import { useState } from "preact/hooks";

/** Hold keeps a control's value, as a page would. */
export function Hold<T>({ start, children }: { start: T; children: (value: T, set: (value: T) => void) => ComponentChildren }) {
  const [value, set] = useState(start);
  return <>{children(value, set)}</>;
}
