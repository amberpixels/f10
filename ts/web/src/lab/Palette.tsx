import { useEffect, useMemo, useRef, useState } from "preact/hooks";

import { parts, rank } from "./fuzzy";

/** isPaletteKey is Cmd+P, or Ctrl+P off macOS. */
export function isPaletteKey(e: KeyboardEvent): boolean {
  return e.key.toLowerCase() === "p" && (e.metaKey || e.ctrlKey) && !e.shiftKey && !e.altKey;
}

interface Props {
  paths: string[];
  onOpen: (path: string) => void;
  onClose: () => void;
}

/** Palette jumps to any file of the run by a fuzzy match on its path. */
export function Palette({ paths, onOpen, onClose }: Props) {
  const [q, setQ] = useState("");
  const [at, setAt] = useState(0);
  const input = useRef<HTMLInputElement>(null);
  const hits = useMemo(() => rank(paths, q), [paths, q]);

  useEffect(() => input.current?.focus(), []);
  useEffect(() => setAt(0), [q]);

  // with the palette open, Ctrl+N and Ctrl+P move through it, as in an editor
  const onKey = (e: KeyboardEvent) => {
    if (e.key === "ArrowDown" || (e.key === "n" && e.ctrlKey)) setAt((i) => Math.min(i + 1, hits.length - 1));
    else if (e.key === "ArrowUp" || (e.key === "p" && e.ctrlKey)) setAt((i) => Math.max(i - 1, 0));
    else if (e.key === "Enter" && hits[at]) onOpen(hits[at].path);
    else if (e.key === "Escape") onClose();
    else return;
    e.preventDefault();
  };

  return (
    <div class="overlay" onClick={(e) => e.target === e.currentTarget && onClose()}>
      <div class="palette" role="dialog" aria-label="Go to file">
        <input
          ref={input}
          value={q}
          placeholder="Go to file"
          spellcheck={false}
          onInput={(e) => setQ((e.target as HTMLInputElement).value)}
          onKeyDown={onKey}
        />
        <ul>
          {hits.map((h, i) => (
            <li key={h.path} class={i === at ? "at" : ""} onMouseEnter={() => setAt(i)} onClick={() => onOpen(h.path)}>
              {parts(h.path, h.ranges).map((p, j) => (p.hit ? <mark key={j}>{p.text}</mark> : p.text))}
            </li>
          ))}
          {hits.length === 0 && <li class="none">no file matches</li>}
        </ul>
      </div>
    </div>
  );
}
