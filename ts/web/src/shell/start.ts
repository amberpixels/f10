/**
 * taskList reads the entries as f10 start takes them, separated by spaces.
 * A comma or an @ inside one is its order, which the daemon parses, so each
 * word goes through whole. `--` between two ids makes a range.
 */
export function taskList(raw: string): { ids: string[]; range: boolean } {
  const range = /(^|\s)--(\s|$)/.test(raw);
  const ids = raw.split(/\s+/).filter((s) => s && s !== "--");
  return { ids, range };
}

export type Reply = { batch: number; attached: boolean; task: string; branch: string };

/**
 * startReply is what a start says it did with a batch, in the ids as the
 * user typed them. It is "" for one task started alone, which is drawn by
 * name. An answer that names neither is a start the daemon queued.
 */
export function startReply(r: Reply, typed: string): string {
  if (r.attached) return `Joined batch ${r.batch}`;
  if (r.batch) return `Batch ${r.batch} runs ${typed}`;
  return r.task || r.branch ? "" : `Queued ${typed}. It starts in a few seconds.`;
}

/** upperIds writes the ids in what was typed as tasks are named, and leaves a profile after a colon alone. */
export function upperIds(typed: string): string {
  return typed.replace(/(^|[\s,+@])([a-z][a-z0-9]*-t?\d+)/gi, (_, before: string, id: string) => before + id.toUpperCase());
}
