// The lab API that `f10 lab` serves (cli/internal/lab/api.go).

export type Status = "added" | "modified" | "deleted" | "unchanged";

export interface RunInfo {
  id: string;
  title: string;
  /** Whatever the source keeps about the run, such as an eval report. */
  summary?: Record<string, unknown>;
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
