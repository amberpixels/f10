import { timestampDate } from "@bufbuild/protobuf/wkt";

import type { DayCandidate, GetCandidatesResponse } from "../../../gen/f10/v1/day_pb";
import type { TaskRef } from "../../../gen/f10/v1/tasks_pb";

/** How old the tracker's read may be before the page asks for a new one on opening. */
export const POOL_STALE_MS = 10 * 60_000;

/** stale says the pool was never read from the tracker, or was read longer ago than POOL_STALE_MS. */
export function stale(res: GetCandidatesResponse, now = Date.now()): boolean {
  return !res.readAt || now - timestampDate(res.readAt).getTime() > POOL_STALE_MS;
}

/** idOf is a candidate's id as the lists compare it. */
export const idOf = (c: DayCandidate) => (c.task?.id ?? "").toUpperCase();

/** outside is the tasks a search found that the pool does not list. */
export function outside(found: TaskRef[], res: GetCandidatesResponse | null): TaskRef[] {
  const listed = new Set([...(res?.candidates ?? []), ...(res?.hidden ?? [])].map(idOf));
  return found.filter((t) => !listed.has(t.id.toUpperCase()));
}

export type Filter = "all" | "pr" | "high" | "follow";

export const FILTERS: { value: Filter; label: string }[] = [
  { value: "all", label: "All" },
  { value: "pr", label: "Has a PR" },
  { value: "high", label: "High priority" },
  { value: "follow", label: "Follow-ups" },
];

/** keeps says whether a filter shows c. A request that merged or closed is no reason to be under Has a PR. */
export function keeps(filter: Filter, c: DayCandidate): boolean {
  switch (filter) {
    case "pr":
      return c.why?.rule === "open request" || (c.putOff && c.pr?.state === "open");
    case "high":
      return c.priority === "urgent" || c.priority === "high";
    case "follow":
      return c.why?.relation === "follow-up of";
    default:
      return true;
  }
}

/** wantsAll says a filter has to pick from the whole pool, past its limit. A search has no limit. */
export const wantsAll = (filter: Filter, query: string, more: number) => filter !== "all" && more > 0 && !query.trim();

/**
 * filtered is the rows a filter shows: the pool's own in their order, then
 * what the whole pool has past the limit.
 */
export function filtered(filter: Filter, pool: DayCandidate[], extra: DayCandidate[] = []): DayCandidate[] {
  const seen = new Set(pool.map(idOf));
  const out = pool.filter((c) => keeps(filter, c));
  for (const c of extra) {
    if (c.hidden || !keeps(filter, c) || seen.has(idOf(c))) continue;
    seen.add(idOf(c));
    out.push(c);
  }
  return out;
}

/** A Kept is a task added to Now from this page, with the ids that stood before it. */
export type Kept = { c: DayCandidate; before: string[] };

/** keep remembers the added tasks at the places they have in shown. */
export function keep(kept: Kept[], shown: DayCandidate[], added: string[]): Kept[] {
  const ids = shown.map(idOf);
  const next = added.flatMap((id) => {
    const at = ids.indexOf(id.toUpperCase());
    return at < 0 ? [] : [{ c: shown[at], before: ids.slice(0, at) }];
  });
  return [...kept, ...next];
}

/** withKept puts the added tasks back where they stood, since the pool drops a task once it is in Now. */
export function withKept(rows: DayCandidate[], kept: Kept[]): DayCandidate[] {
  const out = [...rows];
  for (const { c, before } of kept) {
    const ids = out.map(idOf);
    if (ids.includes(idOf(c))) continue;
    out.splice(Math.max(-1, ...before.map((id) => ids.indexOf(id))) + 1, 0, c);
  }
  return out;
}

/** started says work on c has begun: it is past the idea, or its request is open. */
export function started(c: DayCandidate): boolean {
  return keeps("pr", c) || (!!c.progress?.step && c.progress.step !== "idea");
}

/** groupsOf is the rows in the page's groups, what was put off first, with no empty one. */
export function groupsOf(rows: DayCandidate[]): { name: string; rows: DayCandidate[] }[] {
  const rest = rows.filter((c) => !c.putOff);
  return [
    { name: "Put off", rows: rows.filter((c) => c.putOff) },
    { name: "Already started", rows: rest.filter(started) },
    { name: "Not started", rows: rest.filter((c) => !started(c)) },
  ].filter((g) => g.rows.length > 0);
}

/** The rules a row says already: by its request's link, its step or its group. */
const SAID = ["open request", "started", "backlog", "removed", "put off"];

/** reasonOf is what a candidate's reason adds to its row, "" for nothing. A related task's name is left to its link. */
export function reasonOf(c: DayCandidate): string {
  if (c.why?.takenOver) return "taken over";
  if (!c.why || SAID.includes(c.why.rule)) return "";
  return c.why.related ? c.why.relation : c.why.text;
}
