import { timestampDate, type Timestamp } from "@bufbuild/protobuf/wkt";

import { PhaseStatus } from "../../gen/f10/v1/runs_pb";

export function ago(ts: Timestamp | undefined, now = Date.now()): string {
  if (!ts) return "";
  const s = Math.max(0, Math.round((now - timestampDate(ts).getTime()) / 1000));
  if (s < 60) return "just now";
  if (s < 3600) return `${Math.floor(s / 60)}m ago`;
  if (s < 86400) return `${Math.floor(s / 3600)}h ago`;
  return `${Math.floor(s / 86400)}d ago`;
}

/** clockTime is a time of day as the device shows it, such as 14:05. */
export function clockTime(ts: Timestamp | undefined): string {
  if (!ts) return "";
  return new Intl.DateTimeFormat("en-GB", { hour: "2-digit", minute: "2-digit", hour12: false }).format(timestampDate(ts));
}

/** phaseWord is a phase status as the status command prints it. */
export function phaseWord(p: PhaseStatus): string {
  return PhaseStatus[p]?.toLowerCase() ?? "unknown";
}

/**
 * projectLabel names the project a checkout belongs to: f10 names a task's
 * worktree `<main>.<task>-<slug>`, so the part before the first dot is the
 * main checkout's directory.
 */
export function projectLabel(root: string): string {
  const base = root.split("/").filter(Boolean).pop() ?? root;
  return base.split(".")[0] || base;
}

/** wordsOf is a title's words, without the ids and the commit type it opens with. */
function wordsOf(title: string): string[] {
  const bare = title
    .replace(/^[\s[(]*(?:[A-Za-z][A-Za-z0-9]*-\d+[\s+,&\])]*)+[:-]?\s*/, "")
    .replace(/^[a-z]+(?:\([^)]*\))?!?:\s+/, "");
  return bare.toLowerCase().match(/[\p{L}\p{N}]+/gu) ?? [];
}

/** addsToName reports a request's title that says something its task's name does not. */
export function addsToName(title: string, name: string): boolean {
  const said = new Set(wordsOf(name));
  return wordsOf(title).some((w) => !said.has(w));
}

/** startOfToday is local midnight, where "today" begins on the device. */
export function startOfToday(now = new Date()): Date {
  return new Date(now.getFullYear(), now.getMonth(), now.getDate());
}
