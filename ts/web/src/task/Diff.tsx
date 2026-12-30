import { useMemo } from "preact/hooks";

import "./diff.css";

export interface DiffFile {
  name: string;
  lines: string[];
}

/** filesOf splits a unified diff by file, without git's own header lines. */
export function filesOf(text: string): DiffFile[] {
  const files: DiffFile[] = [];
  let hunk = false;
  for (const line of text.replace(/\n$/, "").split("\n")) {
    if (line.startsWith("diff --git ")) {
      // `a/<name> b/<name>`, both halves the same, since renames are not paired
      const names = line.slice("diff --git ".length);
      files.push({ name: names.slice(2, (names.length - 1) / 2), lines: [] });
      hunk = false;
      continue;
    }
    const file = files.at(-1);
    if (!file) continue;
    // before the first hunk, only what stands in for one is worth a line
    if (line.startsWith("@@")) hunk = true;
    if (hunk || line.startsWith("Binary files ") || /^(new|deleted) file/.test(line)) file.lines.push(line);
  }
  return files;
}

const KINDS: Record<string, string> = { "+": "add", "-": "del", " ": "same", "": "same" };

/** Diff is a unified diff to read. Its long lines scroll in their own file's box. */
export function Diff({ text }: { text: string }) {
  const files = useMemo(() => filesOf(text), [text]);
  return (
    <div class="f-diff">
      {files.map((f) => (
        <section key={f.name}>
          <h4>{f.name}</h4>
          <pre tabIndex={0} aria-label={`The change to ${f.name}`}>
            {f.lines.map((l, i) => (
              <span key={i} class={KINDS[l.slice(0, 1)] ?? "note"}>
                {l || " "}
              </span>
            ))}
          </pre>
        </section>
      ))}
    </div>
  );
}
