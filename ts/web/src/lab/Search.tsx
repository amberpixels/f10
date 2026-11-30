import { useEffect, useRef, useState } from "preact/hooks";

import { search, type Match, type Matches } from "./api";

/** byFile groups matches under their file, in the order they came. */
export function byFile(matches: Match[]): [string, Match[]][] {
  const groups = new Map<string, Match[]>();
  for (const m of matches) {
    const g = groups.get(m.path);
    if (g) g.push(m);
    else groups.set(m.path, [m]);
  }
  return [...groups];
}

interface Props {
  run: string;
  onOpen: (path: string, line: number) => void;
  onClose: () => void;
}

/** Search finds text across the run's after tree and opens a hit in the viewer. */
export function Search({ run, onOpen, onClose }: Props) {
  const [q, setQ] = useState("");
  const [found, setFound] = useState<Matches | { error: string }>();
  const input = useRef<HTMLInputElement>(null);

  useEffect(() => input.current?.focus(), []);

  useEffect(() => {
    if (!q.trim()) return setFound(undefined);
    const ctl = new AbortController();
    const t = setTimeout(() => {
      search(run, q, ctl.signal)
        .then(setFound)
        .catch((e: Error) => e.name !== "AbortError" && setFound({ error: e.message }));
    }, 200);
    return () => {
      clearTimeout(t);
      ctl.abort();
    };
  }, [run, q]);

  return (
    <aside class="search">
      <header>
        <input
          ref={input}
          value={q}
          placeholder="Search the files"
          spellcheck={false}
          onInput={(e) => setQ((e.target as HTMLInputElement).value)}
          onKeyDown={(e) => e.key === "Escape" && onClose()}
        />
        <button type="button" onClick={onClose} aria-label="Close search">
          ×
        </button>
      </header>
      {found && "error" in found && <p class="note bad">{found.error}</p>}
      {found && "matches" in found && (
        <div class="results">
          <p class="note">
            {found.matches.length === 0
              ? "no match"
              : `${found.truncated ? "first " : ""}${found.matches.length} matches`}
          </p>
          {byFile(found.matches).map(([path, ms]) => (
            <section key={path}>
              <h3>{path}</h3>
              {ms.map((m) => (
                <button type="button" key={m.line} class="hit" onClick={() => onOpen(path, m.line)}>
                  <span class="ln">{m.line}</span>
                  <code>{m.text.trimStart()}</code>
                </button>
              ))}
            </section>
          ))}
        </div>
      )}
    </aside>
  );
}
