import { timestampDate, type Timestamp } from "@bufbuild/protobuf/wkt";

import { finished } from "../day";
import type { Listing } from "../now/read";
import { type DayTaskV1, dayTaskV1, type ProgressV1, progressOf, type TaskRefV1, windowOf, type WindowV1 } from "./dayData";

/**
 * Now as a project's template reads it, version 2 of the data. Version 1 is
 * a Day of one date. Here what needs a date is null or false in a project
 * with no working days. This shape is published, so a field that goes is a
 * new version.
 */
export type NowTaskV2 = Omit<DayTaskV1, "carried"> & {
  /** label is the short name the proposal gave, "" with none. */
  label: string;
  /** joinedAt is when the task joined Now, and movedAt when something last happened to it. untouched says that was a week ago or more. */
  joinedAt: string | null;
  movedAt: string | null;
  untouched: boolean;
  /** leftOverSince is the date an unfinished task joined on, when that was an earlier day. */
  leftOverSince: string | null;
  /** mustSince is the date it had to be done on, when that was an earlier day. */
  mustSince: string | null;
  /** windowMissed says its window closed on an earlier day. */
  windowMissed: boolean;
  /** back is set for a task that was put off and is back: the date it was put off on, why, and how ready it was then. */
  back: { putOffOn: string; reason: string; stage: string; next: string } | null;
};

export type NowDataV2 = {
  version: 2;
  project: string;
  /** calendar is the working day, null for a project that has none. working is false on a day off. */
  calendar: { date: string; zone: string; working: boolean } | null;
  groups: { name: string; reason: string }[];
  /** tasks are the ones that finished since finishedSince, then the open ones in order. */
  tasks: NowTaskV2[];
  /** next is the id of the first open task nothing holds back, "" with none. */
  next: string;
  handOrder: boolean;
  /** finishedCount can be more than the finished tasks listed. */
  finishedCount: number;
  finishedSince: string | null;
  /** many says so many tasks are open that the list is no longer a few. */
  many: boolean;
  /** held are the tasks the person took off Now: put off, or sent back to the candidates. */
  held: (TaskRefV1 & { reason: string; putOff: boolean; at: string | null; backOn: string | null; dayNamed: boolean; window: WindowV1 | null })[];
  /** candidates are the tasks that could join, the ones put off first, and candidatesMore the count not listed. */
  candidates: (TaskRefV1 & {
    putOff: boolean;
    putOffAt: string | null;
    /** backOn is the date it is back by itself, and dayNamed says the person named it: else it is the next working day, which a holiday can move. */
    backOn: string | null;
    dayNamed: boolean;
    removed: boolean;
    reason: string;
    progress: ProgressV1 | null;
    why: string;
    priority: string;
    status: string;
  })[];
  candidatesMore: number;
  checkedAt: string | null;
  checkError: string;
  /** actions are the changes this caller may ask for, empty for a reader. */
  actions: string[];
};

const iso = (ts: Timestamp | undefined): string | null => (ts ? timestampDate(ts).toISOString() : null);

/** nowData is Now as version 2 of a template's data. */
export function nowData(project: string, l: Listing, actions: string[]): NowDataV2 {
  return {
    version: 2,
    project,
    calendar: l.calendar ? { date: l.calendar.date, zone: l.calendar.zone, working: l.calendar.working } : null,
    groups: l.groups.map((g) => ({ name: g.name, reason: g.reason })),
    tasks: l.tasks.map((t) => {
      const { carried, ...rest } = dayTaskV1(t);
      return {
        ...rest,
        label: t.label,
        joinedAt: iso(t.joinedAt),
        movedAt: iso(t.movedAt),
        untouched: !finished(t) && t.untouched,
        leftOverSince: t.leftOverSince || null,
        mustSince: t.mustSince || null,
        windowMissed: t.windowMissed,
        back: carried && { putOffOn: carried.from, reason: carried.reason, stage: carried.stage, next: carried.next },
      };
    }),
    next: l.next,
    handOrder: l.handOrder,
    finishedCount: l.finishedCount,
    finishedSince: iso(l.finishedSince),
    many: l.many,
    held: l.held.map((h) => ({ id: h.task?.id ?? "", title: h.task?.title ?? "", reason: h.reason, putOff: h.putOff, at: iso(h.at), backOn: h.backOn || null, dayNamed: h.dayNamed, window: windowOf(h.window) })),
    candidates: l.candidates.map((c) => ({
      id: c.task?.id ?? "",
      title: c.task?.title ?? "",
      putOff: c.putOff,
      putOffAt: iso(c.putOffAt),
      backOn: c.backOn || null,
      dayNamed: c.dayNamed,
      removed: c.removed,
      reason: c.reason,
      progress: progressOf(c.progress),
      why: c.why?.text ?? "",
      priority: c.priority,
      status: c.status,
    })),
    candidatesMore: l.candidatesMore,
    checkedAt: iso(l.checkedAt),
    checkError: l.checkError,
    actions,
  };
}
