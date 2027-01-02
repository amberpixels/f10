import { create } from "@bufbuild/protobuf";
import { timestampDate, type Timestamp } from "@bufbuild/protobuf/wkt";

import type { Progress } from "../../../gen/f10/v1/board_pb";
import { DayMovedSchema, DayOutSchema, DaySchema, DayTaskState, type Day, type DayTask } from "../../../gen/f10/v1/day_pb";
import type { DayWindow } from "../../../gen/f10/v1/events_pb";
import { dateIn } from "../day";
import { cap } from "../task/progress";
import { offToday, type Listing } from "../now/read";

/**
 * The Day as a project's template reads it, version 1 of the data. This shape is published: a
 * template is written against it, so a change to it is a new version, and
 * the API's own messages may change without it.
 */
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
  /** yours names what a person set: group, note, after, window, added, must. */
  yours: string[];
  /** must says the task is to be done on this date, and alone that its change deploys by itself. */
  must: boolean;
  alone: boolean;
  /** noteOutdated says every fact the note was about has cleared. */
  noteOutdated: boolean;
  /** takenOver marks a teammate's task the reader started on this machine. */
  takenOver: boolean;
  stage: string;
  next: string;
  /** progress is the task's bar, null for a task the board does not hold. It was added to version 1: a template that ignores it reads as before. */
  progress: ProgressV1 | null;
  /** members are the tasks the task's request delivers when it is a bundle, the lead first, else empty. It was added to version 1. */
  members: MemberV1[];
};

/** One task of a bundle: its own bar, its own request where it came in as one, and who has to accept it. */
export type MemberV1 = TaskRefV1 & {
  url: string;
  /** pr is the member's own request, merged into the bundle's branch, null for one built in that branch. */
  pr: { number: number; url: string } | null;
  progress: ProgressV1 | null;
  /** signOff is null for a task nobody has to accept. you says the reader is the person asked. */
  signOff: { who: string; given: boolean; you: boolean } | null;
};

/** How far a task is and whose move it is, as the built-in Day's bar draws it. */
export type ProgressV1 = {
  /** step is idea, planned, built, reviewed, ready or done. */
  step: string;
  /** word is what is true now of the step, such as Building, then Built. */
  word: string;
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
  /** holds are the facts that keep the task from merging, such as conflict or review. */
  holds: string[];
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
  /** leftOut holds only what the person removed. */
  leftOut: (TaskRefV1 & { reason: string; yours: boolean })[];
  /** candidates are the reader's tasks that could join the Day, closest to done first, and candidatesMore the count not listed. */
  candidates: (TaskRefV1 & {
    removed: boolean;
    reason: string;
    progress: ProgressV1 | null;
    /** why is the reason the task is in the pool, such as "open PR" or "backlog". */
    why: string;
    /** priority is urgent, high, medium or low, and "" with none. status is the tracker's own word. */
    priority: string;
    status: string;
  })[];
  candidatesMore: number;
  /** handOrder says the person's order stands, so no fact moves a task. */
  handOrder: boolean;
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

export const windowOf = (w: DayWindow | undefined): WindowV1 | null =>
  w && (w.start || w.end) ? { start: iso(w.start), end: iso(w.end), zone: w.zone } : null;

const stateOf = (s: DayTaskState): DayTaskV1["state"] =>
  s === DayTaskState.FINISHED ? "finished" : s === DayTaskState.CLOSED ? "closed" : "planned";

export const progressOf = (p: Progress | undefined): ProgressV1 | null =>
  p
    ? {
        step: p.step,
        word: p.word || cap(p.step),
        round: p.round,
        mover: p.mover,
        who: p.who,
        you: p.viewer,
        move: p.move,
        part: p.part,
        parts: p.parts.map((x) => ({ number: x.number, url: x.url })),
        left: p.left,
        holds: [...p.holds],
      }
    : null;

/**
 * dayOf is what version 1 shows: a saved Day, or Now as a Day of the date it
 * is at, since that version has to name one.
 */
export function dayOf(l: Listing, at: number): Day {
  if (l.saved) return l.saved;
  const zone = l.calendar?.zone || Intl.DateTimeFormat().resolvedOptions().timeZone;
  return create(DaySchema, {
    date: l.calendar?.date || dateIn(zone, at),
    zone,
    saved: l.tasks.length + l.held.length > 0,
    editable: true,
    groups: l.groups,
    tasks: l.tasks,
    leftOut: l.held.filter((h) => !h.putOff).map((h) => create(DayOutSchema, { task: h.task, reason: h.reason, yours: true })),
    moved: offToday(l).map((h) => create(DayMovedSchema, { task: h.task, to: h.backOn, reason: h.reason, window: h.window, stage: h.stage, next: h.next })),
    next: l.next,
    checkedAt: l.checkedAt,
    checkError: l.checkError,
    earlier: l.lastDay,
    candidates: l.candidates,
    candidatesMore: l.candidatesMore,
    handOrder: l.handOrder,
    teammates: l.teammates,
  });
}

/** dayTaskV1 is one task as both versions read it. */
export const dayTaskV1 = (t: DayTask): DayTaskV1 => ({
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
  must: t.must,
  alone: t.alone,
  noteOutdated: t.noteOutdated,
  takenOver: t.takenOver,
  progress: progressOf(t.progress),
  members: t.members.map((m) => ({
    id: m.task?.id ?? "",
    title: m.task?.title ?? "",
    url: m.task?.url ?? "",
    pr: m.pr ? { number: m.pr.number, url: m.pr.url } : null,
    progress: progressOf(m.progress),
    signOff: m.signOff?.who ? { who: m.signOff.who, given: m.signOff.given, you: m.signOff.viewer } : null,
  })),
});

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
    tasks: day.tasks.map(dayTaskV1),
    leftOut: day.leftOut.map((o) => ({ id: o.task?.id ?? "", title: o.task?.title ?? "", reason: o.reason, yours: o.yours })),
    candidates: day.candidates.map((c) => ({
      id: c.task?.id ?? "",
      title: c.task?.title ?? "",
      removed: c.removed,
      reason: c.reason,
      progress: progressOf(c.progress),
      why: c.why?.text ?? "",
      priority: c.priority,
      status: c.status,
    })),
    candidatesMore: day.candidatesMore,
    handOrder: day.handOrder,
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
