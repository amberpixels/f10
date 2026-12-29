import { timestampDate, type Timestamp } from "@bufbuild/protobuf/wkt";

import { DayTaskState, type Day } from "../../../gen/f10/v1/day_pb";
import type { DayWindow } from "../../../gen/f10/v1/events_pb";

/**
 * The Day as a project's template reads it. This shape is published: a
 * template is written against it, so a change to it is a new version, and
 * the API's own messages may change without it.
 */
export const DAY_DATA_VERSION = 1;

/** The versions this client can still produce. */
export const DAY_DATA_SUPPORTED = [1];

export type WindowV1 = { start: string | null; end: string | null; zone: string };
export type TaskRefV1 = { id: string; title: string };

export type DayTaskV1 = TaskRefV1 & {
  url: string;
  pr: { number: number; title: string; url: string; state: string; checks: string } | null;
  group: string;
  note: string;
  /** after are the tasks that must land before this one. */
  after: TaskRefV1[];
  window: WindowV1 | null;
  additions: number;
  deletions: number;
  state: "planned" | "finished" | "closed";
  landedAt: string | null;
  carried: { from: string; reason: string; stage: string; next: string } | null;
  /** yours names what a person set: group, note, after, window, added. */
  yours: string[];
  stage: string;
  next: string;
  /** progress is the task's bar, null for a task the board does not hold. It was added to version 1: a template that ignores it reads as before. */
  progress: ProgressV1 | null;
};

/** How far a task is and whose move it is, as the built-in Day's bar draws it. */
export type ProgressV1 = {
  /** step is idea, planned, built, reviewed, ready or done. */
  step: string;
  /** round is the review round, 0 before the second. */
  round: number;
  /** mover is person, agent or blocked, "" where nothing is owed. */
  mover: string;
  /** who names a person's move, and you says the reader is that person. */
  who: string;
  you: boolean;
  move: string;
  /** part is the current part's number, 0 for a task with one request. */
  part: number;
  parts: { number: number; url: string }[];
  /** left is what a declared part leaves of the task. */
  left: string;
};

export type DayDataV1 = {
  version: 1;
  project: string;
  date: string;
  zone: string;
  saved: boolean;
  editable: boolean;
  groups: { name: string; reason: string }[];
  tasks: DayTaskV1[];
  leftOut: (TaskRefV1 & { reason: string; yours: boolean })[];
  moved: (TaskRefV1 & { to: string; reason: string; window: WindowV1 | null; stage: string; next: string })[];
  /** next is the id of the first unfinished task nothing holds back, "" with none. */
  next: string;
  checkedAt: string | null;
  checkError: string;
  earlier: string;
  later: string;
  /** actions are the changes this caller may ask for, empty for a reader or a past Day. */
  actions: string[];
};

const iso = (ts: Timestamp | undefined): string | null => (ts ? timestampDate(ts).toISOString() : null);

const windowOf = (w: DayWindow | undefined): WindowV1 | null =>
  w && (w.start || w.end) ? { start: iso(w.start), end: iso(w.end), zone: w.zone } : null;

const stateOf = (s: DayTaskState): DayTaskV1["state"] =>
  s === DayTaskState.FINISHED ? "finished" : s === DayTaskState.CLOSED ? "closed" : "planned";

/** dayData is day as version 1 of a template's data. */
export function dayData(project: string, day: Day, actions: string[]): DayDataV1 {
  return {
    version: 1,
    project,
    date: day.date,
    zone: day.zone,
    saved: day.saved,
    editable: day.editable,
    groups: day.groups.map((g) => ({ name: g.name, reason: g.reason })),
    tasks: day.tasks.map((t) => ({
      id: t.task?.id ?? "",
      title: t.task?.title ?? "",
      url: t.task?.url ?? "",
      pr: t.pr ? { number: t.pr.number, title: t.pr.title, url: t.pr.url, state: t.pr.state, checks: t.pr.checks } : null,
      group: t.group,
      note: t.note,
      after: t.after.map((a) => ({ id: a.id, title: a.title })),
      window: windowOf(t.window),
      additions: t.additions,
      deletions: t.deletions,
      state: stateOf(t.state),
      landedAt: iso(t.landedAt),
      carried: t.carried ? { from: t.carried.from, reason: t.carried.reason, stage: t.carried.stage, next: t.carried.next } : null,
      yours: [...t.yours],
      stage: t.stage,
      next: t.next?.text ?? "",
      progress: t.progress
        ? {
            step: t.progress.step,
            round: t.progress.round,
            mover: t.progress.mover,
            who: t.progress.who,
            you: t.progress.viewer,
            move: t.progress.move,
            part: t.progress.part,
            parts: t.progress.parts.map((p) => ({ number: p.number, url: p.url })),
            left: t.progress.left,
          }
        : null,
    })),
    leftOut: day.leftOut.map((o) => ({ id: o.task?.id ?? "", title: o.task?.title ?? "", reason: o.reason, yours: o.yours })),
    moved: day.moved.map((m) => ({
      id: m.task?.id ?? "",
      title: m.task?.title ?? "",
      to: m.to,
      reason: m.reason,
      window: windowOf(m.window),
      stage: m.stage,
      next: m.next,
    })),
    next: day.next,
    checkedAt: iso(day.checkedAt),
    checkError: day.checkError,
    earlier: day.earlier,
    later: day.later,
    actions,
  };
}
