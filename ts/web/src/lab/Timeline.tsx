import { useEffect, useRef, useState } from "preact/hooks";

import type { Step } from "./api";
import { clock, duration } from "./steps";

interface Props {
  steps: Step[];
  /** The step the address names. */
  selected?: number;
  onPick: (s: Step) => void;
}

/**
 * Timeline lists a run's steps in order: each call with its start and
 * duration, the agent's text between them, and each turn's end. A row opens
 * to its input and output.
 */
export function Timeline({ steps, selected, onPick }: Props) {
  const [open, setOpen] = useState<Set<number>>(new Set());
  const list = useRef<HTMLOListElement>(null);

  useEffect(() => {
    if (selected === undefined) return;
    list.current?.querySelector(`[data-n="${selected}"]`)?.scrollIntoView({ block: "nearest" });
  }, [selected]);

  const toggle = (s: Step) => {
    const next = new Set(open);
    if (!next.delete(s.n)) next.add(s.n);
    setOpen(next);
    onPick(s);
  };

  return (
    <aside class="timeline">
      <header>
        <h2>Timeline</h2>
        <span class="counts">{steps.filter((s) => s.kind === "call").length} calls</span>
      </header>
      {steps.length === 0 && <p class="note">This run has no transcript.</p>}
      <ol ref={list}>
        {steps.map((s) => (
          <li key={s.n} data-n={s.n} class={`${s.kind}${s.n === selected ? " current" : ""}${s.sub ? " sub" : ""}`}>
            {s.kind === "text" && <p class="say">{s.text}</p>}
            {s.kind === "turn" && (
              <div class="end">
                <span class={s.error ? "bad" : ""}>end of turn</span>
                {s.cost_usd !== undefined && <span>${s.cost_usd.toFixed(2)}</span>}
                {s.dur_ms !== undefined && <span>{duration(s.dur_ms)}</span>}
              </div>
            )}
            {s.kind === "call" && <Call step={s} open={open.has(s.n)} onClick={() => toggle(s)} />}
          </li>
        ))}
      </ol>
    </aside>
  );
}

function Call({ step: s, open, onClick }: { step: Step; open: boolean; onClick: () => void }) {
  return (
    <>
      <button type="button" class="row" onClick={onClick} aria-expanded={open}>
        <span class="n">#{s.n}</span>
        <span class="at">{clock(s.at_ms)}</span>
        <span class="dur">{s.dur_ms !== undefined ? duration(s.dur_ms) : ""}</span>
        <span class="tool">{s.tool}</span>
        <span class="subject">{s.subject}</span>
        {s.error && <span class="bad">✗</span>}
      </button>
      {s.outside && <p class="hint">outside the repo</p>}
      {s.overwritten && <p class="hint">every line it wrote was replaced later</p>}
      {open && (
        <div class="io">
          <h5>input</h5>
          <pre>{input(s)}</pre>
          <h5>output</h5>
          <pre class={s.error ? "bad" : ""}>{s.output || "(none)"}</pre>
        </div>
      )}
    </>
  );
}

/** input shows a command or a written file as text, any other input as JSON. */
function input(s: Step): string {
  const i = (s.input ?? {}) as Record<string, unknown>;
  if (s.tool === "Bash" && typeof i.command === "string") return i.command;
  if (s.tool === "Write" && typeof i.content === "string") return `${String(i.file_path)}\n\n${i.content}`;
  return JSON.stringify(i, null, 2);
}
