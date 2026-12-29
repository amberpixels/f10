import { useEffect, useRef } from "preact/hooks";

import "./log.css";

/** How far from the end still counts as reading the end, in pixels. */
const NEAR_END = 24;

/**
 * Log is a server's or a check's output. It follows the end until the person
 * scrolls up, and again once they are back there. Give it a key per source,
 * so that another one starts at its end.
 */
export function Log({ label, text, empty = "No output yet." }: { label: string; text: string; empty?: string }) {
  const box = useRef<HTMLPreElement>(null);
  const follows = useRef(true);
  useEffect(() => {
    const el = box.current;
    if (el && follows.current) el.scrollTop = el.scrollHeight;
  }, [text]);
  return (
    <pre
      ref={box}
      class="f-log"
      // not role=log, which would read every line of a server aloud
      role="region"
      aria-label={label}
      tabIndex={0}
      onScroll={(e) => {
        const el = e.currentTarget;
        follows.current = el.scrollHeight - el.scrollTop - el.clientHeight < NEAR_END;
      }}
    >
      {text || empty}
    </pre>
  );
}
