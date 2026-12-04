import type { LineRange, Span, Step } from "./api";

/** parseLines reads the line parameter: one line, or a range as 12-18. */
export function parseLines(v: string | null): LineRange | undefined {
  const m = /^(\d+)(?:-(\d+))?$/.exec(v ?? "");
  if (!m) return undefined;
  const start = Number(m[1]);
  const end = m[2] ? Number(m[2]) : start;
  if (start < 1 || end < start) return undefined;
  return { start, end };
}

export function formatLines(r: LineRange): string {
  return r.start === r.end ? String(r.start) : `${r.start}-${r.end}`;
}

/** Writers is what an annotation carries: the steps that wrote its span. */
export interface Writers {
  steps: number[];
}

/**
 * marks is one annotation per span, on its last line, so a block one edit
 * wrote carries one mark rather than one per line.
 */
export function marks(spans: Span[]): { lineNumber: number; metadata: Writers }[] {
  return spans.map((s) => ({ lineNumber: s.end, metadata: { steps: s.steps } }));
}

/** markLabel names the step that wrote a span last, then the others. */
export function markLabel(writers: number[], steps: Step[] | undefined): { last: number; text: string } {
  const last = writers[writers.length - 1]!;
  const tool = steps?.[last]?.tool;
  const rest = writers.slice(0, -1);
  const also = rest.length ? ` · also ${rest.map((n) => `#${n}`).join(", ")}` : "";
  return { last, text: `#${last}${tool ? ` ${tool}` : ""}${also}` };
}

/** clock is ms since the run began as m:ss. */
export function clock(ms: number): string {
  const s = Math.floor(ms / 1000);
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
}

/** duration is a short span: 340ms, 4.2s, 3m10s. */
export function duration(ms: number): string {
  if (ms < 1000) return `${ms}ms`;
  if (ms < 60000) return `${(ms / 1000).toFixed(1)}s`;
  const s = Math.round(ms / 1000);
  return `${Math.floor(s / 60)}m${s % 60}s`;
}

/** opens says whether a step links to a file of the run. */
export function opens(s: Step): s is Step & { path: string } {
  return s.kind === "call" && !!s.path && !s.outside;
}
