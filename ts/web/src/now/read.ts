import type { MessageInitShape } from "@bufbuild/protobuf";
import { timestampDate, type Timestamp } from "@bufbuild/protobuf/wkt";

import type { Day, DayCandidate, DayTask, DayTeammate } from "../../../gen/f10/v1/day_pb";
import type { DayGroup, NowEditedSchema } from "../../../gen/f10/v1/events_pb";
import type { Now, NowHeld } from "../../../gen/f10/v1/now_pb";
import { finished } from "../day";
import { clockTime, dayWord } from "../format";
import { api } from "../store";

/** One change a person makes to Now. */
export type NowChange = MessageInitShape<typeof NowEditedSchema>["change"];

/** A Listing is what the page draws: Now, or a Day saved before it. */
export type Listing = {
  groups: DayGroup[];
  /** tasks are the finished ones, then the open ones in order. */
  tasks: DayTask[];
  next: string;
  handOrder: boolean;
  /** finishedCount can be more than the finished tasks listed. finishedSince is unset where nothing says since when. */
  finishedCount: number;
  finishedSince?: Timestamp;
  /** many says so many are open that the list is no longer a few. */
  many: boolean;
  /** held are the tasks the person put off or sent back. */
  held: NowHeld[];
  candidates: DayCandidate[];
  candidatesMore: number;
  teammates: DayTeammate[];
  checkedAt?: Timestamp;
  checkError: string;
  /** lastDay is the date of the newest saved Day, "" with none. */
  lastDay: string;
  /** saved is the Day this is, read-only and about one date. It is unset for Now. */
  saved?: Day;
};

export function listingOf(now: Now): Listing {
  return {
    groups: now.groups,
    tasks: [...now.finished, ...now.tasks],
    next: now.next,
    handOrder: now.handOrder,
    finishedCount: now.finishedCount,
    finishedSince: now.finishedSince,
    many: now.many,
    held: now.held,
    candidates: now.candidates,
    candidatesMore: now.candidatesMore,
    teammates: now.teammates,
    checkedAt: now.checkedAt,
    checkError: now.checkError,
    lastDay: now.lastDay,
  };
}

/** listingOfDay is a saved Day as it stood. */
export function listingOfDay(day: Day): Listing {
  return {
    groups: day.groups,
    tasks: day.tasks,
    next: day.next,
    handOrder: day.handOrder,
    finishedCount: day.tasks.filter(finished).length,
    many: false,
    held: [],
    candidates: day.candidates,
    candidatesMore: day.candidatesMore,
    teammates: day.teammates,
    checkedAt: day.checkedAt,
    checkError: day.checkError,
    lastDay: "",
    saved: day,
  };
}

/**
 * finishedWord is what the finished tasks have in common: "merged" where each
 * one had a request, and "finished" where one had none or is not listed.
 */
export function finishedWord(l: Listing): "merged" | "finished" {
  const done = l.tasks.filter(finished);
  return l.finishedCount <= done.length && done.every((t) => !!t.pr) ? "merged" : "finished";
}

/** sinceWord is a time as "since 14:05", or "since 28 Dec" when that was another date. */
export function sinceWord(ts: Timestamp | undefined, now: number): string {
  if (!ts) return "";
  const sameDate = timestampDate(ts).toDateString() === new Date(now).toDateString();
  return `since ${sameDate ? clockTime(ts) : dayWord(ts, now)}`;
}

const drawn = (now: Now | undefined) => (now ? listingOf(now) : undefined);

/** readNow reads Now, asking the host first with check. */
export const readNow = async (project: string, check: boolean) => drawn((await api.now.getNow({ project, check })).now);

/** editNow saves one change, about task unless it is an order. */
export const editNow = async (project: string, task: string, change: NowChange) => drawn((await api.now.editNow({ project, edit: { task, change } })).now);

/** addToNow puts a task in Now as the person's own choice. */
export const addToNow = (project: string, task: string) => editNow(project, task, { case: "added", value: { task } });

/** putOff takes a task off Now, to the top of the candidates. */
export const putOff = async (project: string, task: string, reason: string) => drawn((await api.now.putOff({ project, task, reason })).now);
