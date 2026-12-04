// The lab API that `f10 lab` serves (cli/internal/lab/api.go).

export type Status = "added" | "modified" | "deleted" | "unchanged";

export interface RunInfo {
  id: string;
  title: string;
  /** Whatever the source keeps about the run, such as an eval report. */
  summary?: Record<string, unknown>;
  /** What the source could not read, such as why the run has no transcript. */
  note?: string;
}

export interface LabFile {
  path: string;
  status: Status;
  link?: boolean;
}

export interface Match {
  path: string;
  line: number;
  text: string;
}

export interface Matches {
  matches: Match[];
  truncated: boolean;
}

async function get(path: string, signal?: AbortSignal): Promise<Response> {
  const r = await fetch(path, { signal });
  if (!r.ok) throw new Error(`${path}: ${r.status} ${(await r.text()).trim()}`);
  return r;
}

const runPath = (run: string) => `/api/runs/${encodeURIComponent(run)}`;

export const runs = async (): Promise<RunInfo[]> => (await get("/api/runs")).json();

export const files = async (run: string): Promise<LabFile[]> => (await get(`${runPath(run)}/files`)).json();

/** content is a file as one side holds it, or null when that side has none. */
export async function content(run: string, side: "before" | "after", path: string): Promise<Uint8Array | null> {
  const q = new URLSearchParams({ side, path });
  const r = await fetch(`${runPath(run)}/content?${q}`);
  if (r.status === 404) return null;
  if (!r.ok) throw new Error(`${path}: ${r.status} ${(await r.text()).trim()}`);
  return new Uint8Array(await r.arrayBuffer());
}

export async function search(run: string, q: string, signal?: AbortSignal): Promise<Matches> {
  return (await get(`${runPath(run)}/search?${new URLSearchParams({ q })}`, signal)).json();
}

/** LineRange is lines start to end of the after tree, 1-based, inclusive. */
export interface LineRange {
  start: number;
  end: number;
}

/** A FileRange is lines of one file of the after tree. */
export interface FileRange extends LineRange {
  path: string;
}

/** A Step is a tool call, a block of the agent's text, or a turn's end. */
export interface Step {
  n: number;
  kind: "call" | "text" | "turn";
  at_ms: number;
  dur_ms?: number;
  tool?: string;
  subject?: string;
  /** The run path a file tool names. */
  path?: string;
  /** The file a file tool names lies outside the run's repo. */
  outside?: boolean;
  /** A subagent made the call. */
  sub?: boolean;
  error?: boolean;
  input?: unknown;
  output?: string;
  text?: string;
  cost_usd?: number;
  /** Where the after tree still holds what this call wrote, file by file. */
  lines?: FileRange[];
  /** Every line this call wrote was replaced later. */
  overwritten?: boolean;
}

/** A Span is lines written by the same steps, in the order they wrote. */
export interface Span extends LineRange {
  steps: number[];
}

export interface FileWriters {
  spans: Span[];
  /** Set when a command the replay cannot follow changed the file too. */
  note?: string;
}

export interface Timeline {
  steps: Step[];
  files: Record<string, FileWriters>;
}

export const timeline = async (run: string): Promise<Timeline> => (await get(`${runPath(run)}/steps`)).json();

/** A ComparedFile is one path of either compared run, with its status in each. */
export interface ComparedFile {
  path: string;
  a: Status;
  b: Status;
  /** The two after trees hold the same thing at this path. */
  same: boolean;
  link?: boolean;
}

export interface Comparison {
  a: RunInfo;
  b: RunInfo;
  files: ComparedFile[];
}

/** CompareError is a failed comparison; refused is the server saying the pair cannot be compared, and the message its reason. */
export class CompareError extends Error {
  constructor(
    message: string,
    readonly refused: boolean,
  ) {
    super(message);
  }
}

/** compare lines up two runs of one before tree; the server refuses any other pair with its reason. */
export async function compare(a: string, b: string): Promise<Comparison> {
  const r = await fetch(`/api/compare?${new URLSearchParams({ a, b })}`);
  if (!r.ok) throw new CompareError((await r.text()).trim() || `${r.status}`, r.status === 409);
  return r.json();
}
