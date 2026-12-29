import { timestampDate, type Timestamp } from "@bufbuild/protobuf/wkt";

import { PhaseStatus } from "../../gen/f10/v1/runs_pb";

/** ago is how long since, "6 min ago", within a day, and the date after that. */
export function ago(ts: Timestamp | undefined, now = Date.now()): string {
  if (!ts) return "";
  const at = timestampDate(ts);
  const s = Math.max(0, Math.round((now - at.getTime()) / 1000));
  if (s < 60) return "just now";
  if (s < 3600) return `${Math.floor(s / 60)} min ago`;
  if (s < 86400) return `${Math.floor(s / 3600)} h ago`;
  const year = at.getFullYear() === new Date(now).getFullYear() ? undefined : "numeric";
  return new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "short", year }).format(at);
}

/** dayWord is a date such as "18 Dec", with its year when that is not this one. zone is for a date with no time of day, which UTC holds. */
export function dayWord(ts: Timestamp, now = Date.now(), zone?: "UTC"): string {
  const d = timestampDate(ts);
  const year = d.getFullYear() === new Date(now).getFullYear() ? undefined : "numeric";
  return new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "short", year, timeZone: zone }).format(d);
}

/** when is how long ago within a day, and the date after that. */
export function when(ts: Timestamp | undefined, now = Date.now()): string {
  if (!ts) return "";
  return now - timestampDate(ts).getTime() < 86_400_000 ? ago(ts, now) : dayWord(ts, now);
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

/** A task's worktree beside its main checkout: `<main>.<TASK-ID>-<slug>`, or `<main>.<ID>+<ID>-<slug>` for a bundle. */
const WORKTREE = /\.[A-Za-z][A-Za-z0-9]*-T?\d+[+-][^/]*$/;

/** isWorktree reports a task's worktree, apart from a main checkout whose own name may hold a dot. */
export function isWorktree(root: string): boolean {
  return WORKTREE.test(root.replace(/\/+$/, ""));
}

/** mainOf is the main checkout a path belongs to. */
export function mainOf(root: string): string {
  return root.replace(/\/+$/, "").replace(WORKTREE, "");
}

/** projectOf is the name a tab holds a project by. A task's worktree goes when the task is finished, so its main checkout stands for it. */
export function projectOf(named: string): string {
  return isWorktree(named) ? mainOf(named) : named;
}

const isPath = (project: string) => project.startsWith("/");
const isId = (project: string) => !isPath(project) && project.includes("/");

/**
 * sameProject says two names mean one project. A page holds a project's id or
 * a checkout's path, and nothing the daemon answers joins the two, so an id
 * and a path are compared by their directory name. Two ids, or two paths, are
 * compared whole: two owners may each have a repo of that name.
 */
export function sameProject(a: string, b: string): boolean {
  if (!a || !b) return false;
  if ((isPath(a) && isPath(b)) || (isId(a) && isId(b))) return mainOf(a) === mainOf(b);
  return projectLabel(a) === projectLabel(b);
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
