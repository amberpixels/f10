import { timestampDate, type Timestamp } from "@bufbuild/protobuf/wkt";

import { DayTaskState, type DayTask } from "../../gen/f10/v1/day_pb";
import type { DayWindow } from "../../gen/f10/v1/events_pb";
import { cap } from "./task/progress";

export const taskId = (t: DayTask) => t.task?.id ?? "";
export const finished = (t: DayTask) => t.state === DayTaskState.FINISHED;
export const planned = (t: DayTask) => t.state === DayTaskState.PLANNED || t.state === DayTaskState.UNSPECIFIED;
/** anchor is where a task stands in the page, for a link to it. */
export const anchor = (task: string) => `day-task-${task}`;

/** The radius of a task's circle: the smallest and the largest it is drawn. */
export const R_MIN = 8;
export const R_MAX = 24;
/** A change this large or larger draws at R_MAX. */
const LINES_MAX = 2000;

/**
 * radius is the circle of a change of that many lines. Its area follows the
 * size, between a floor that keeps a one-line change visible and a ceiling
 * that keeps a huge one on the page.
 */
export function radius(lines: number): number {
  const share = Math.min(1, Math.max(0, lines) / LINES_MAX);
  return Math.sqrt(R_MIN * R_MIN + share * (R_MAX * R_MAX - R_MIN * R_MIN));
}

/** How many groups get a colour of their own. Past it they share the neutral one. */
export const GROUP_COLOURS = 3;

/** groupClass is the colour class of the group at index i of the Day's groups. */
export function groupClass(i: number): string {
  return i >= 0 && i < GROUP_COLOURS ? `g${i}` : "gx";
}

/** A run is neighbouring tasks of one group: where it starts and how many it holds. */
export type GroupRun = { name: string; start: number; length: number };

/** groupRuns is the runs of a Day's tasks, by each task's group in order. A task with no group is in none. */
export function groupRuns(groups: string[]): GroupRun[] {
  const out: GroupRun[] = [];
  groups.forEach((name, i) => {
    const last = out[out.length - 1];
    if (!name) return;
    if (last && last.name === name && last.start + last.length === i) last.length++;
    else out.push({ name, start: i, length: 1 });
  });
  return out;
}

/** How long before its end a window starts to warn. */
export const WARN_MS = 60 * 60 * 1000;

function clock(ts: Timestamp, zone: string): string {
  const opts: Intl.DateTimeFormatOptions = { hour: "2-digit", minute: "2-digit", hour12: false };
  try {
    return new Intl.DateTimeFormat("en-GB", { ...opts, timeZone: zone || undefined }).format(timestampDate(ts));
  } catch {
    // a zone this browser does not know: the device's own
    return new Intl.DateTimeFormat("en-GB", opts).format(timestampDate(ts));
  }
}

/** windowText is a window in its own zone, with the zone named, such as "before 07:00 Europe/Berlin". It is "" for none. */
export function windowText(w: DayWindow | undefined): string {
  if (!w || (!w.start && !w.end)) return "";
  const text = !w.start
    ? `before ${clock(w.end!, w.zone)}`
    : !w.end
      ? `from ${clock(w.start, w.zone)}`
      : `${clock(w.start, w.zone)}-${clock(w.end, w.zone)}`;
  return w.zone ? `${text} ${w.zone}` : text;
}

function minutes(ms: number): string {
  const m = Math.max(1, Math.round(ms / 60000));
  return m < 60 ? `${m} min` : `${Math.floor(m / 60)} h ${m % 60} min`;
}

/**
 * windowWarning says a window is about to close or has closed, "" while
 * there is time or for a window with no end.
 */
export function windowWarning(w: DayWindow | undefined, now: number): string {
  if (!w?.end) return "";
  const left = timestampDate(w.end).getTime() - now;
  if (left <= 0) return `closed ${minutes(-left)} ago`;
  return left <= WARN_MS ? `closes in ${minutes(left)}` : "";
}

/** sizeText is a change's size as "+40 -2", "" when nothing is known. */
export function sizeText(additions: number, deletions: number): string {
  return additions + deletions > 0 ? `+${additions} -${deletions}` : "";
}

/** moved is ids with the one at index i moved by step places, unchanged at an end. */
export function moved(ids: string[], i: number, step: number): string[] {
  const j = i + step;
  if (i < 0 || j < 0 || j >= ids.length) return ids;
  const out = [...ids];
  [out[i], out[j]] = [out[j], out[i]];
  return out;
}

/** zoneWords is an IANA zone as a person says it: "Lisbon time". */
export function zoneWords(zone: string): string {
  const city = zone.split("/").pop()?.replace(/_/g, " ") ?? "";
  return zone.includes("/") ? `${city} time` : city;
}

/** windowLine is when a task must land, with a warning before it once its end is near, "" for no window. */
export function windowLine(w: DayWindow | undefined, now: number): { text: string; warn: boolean } {
  if (!w || (!w.start && !w.end)) return { text: "", warn: false };
  const when = !w.start
    ? `before ${clock(w.end!, w.zone)}`
    : !w.end
      ? `after ${clock(w.start, w.zone)}`
      : `between ${clock(w.start, w.zone)} and ${clock(w.end, w.zone)}`;
  const must = `must land ${when}${w.zone && `, ${zoneWords(w.zone)}`}`;
  const warning = windowWarning(w, now);
  return { text: warning ? `${cap(warning)}: ${must}` : cap(must), warn: !!warning };
}

const noon = (date: string) => new Date(`${date}T12:00:00Z`);

function written(date: string, opts: Intl.DateTimeFormatOptions): string {
  const d = noon(date);
  if (Number.isNaN(d.getTime())) return date;
  return new Intl.DateTimeFormat("en-GB", { ...opts, timeZone: "UTC" }).format(d);
}

/** shortDate is a YYYY-MM-DD as "28 Dec". */
export const shortDate = (date: string) => written(date, { day: "numeric", month: "short" });

/** longDate is a YYYY-MM-DD as "Tuesday, 29 December", with its year when it is not the year of today. */
export function longDate(date: string, today = date): string {
  const text = `${written(date, { weekday: "long" })}, ${written(date, { day: "numeric", month: "long" })}`;
  return date.slice(0, 4) === today.slice(0, 4) ? text : `${text} ${date.slice(0, 4)}`;
}

/** dayAfter is the date after date, as YYYY-MM-DD: the first day a task can move to. */
export function dayAfter(date: string): string {
  const d = new Date(`${date}T00:00:00Z`);
  if (Number.isNaN(d.getTime())) return "";
  d.setUTCDate(d.getUTCDate() + 1);
  return d.toISOString().slice(0, 10);
}

/** dateIn is the date it is in zone, as YYYY-MM-DD. */
export function dateIn(zone: string, now: number): string {
  const opts: Intl.DateTimeFormatOptions = { year: "numeric", month: "2-digit", day: "2-digit" };
  try {
    return new Intl.DateTimeFormat("en-CA", { ...opts, timeZone: zone || undefined }).format(now);
  } catch {
    return new Intl.DateTimeFormat("en-CA", opts).format(now);
  }
}

/** moveLabel names a move to the next working day. Only the server knows the working days, so it says tomorrow only from today, before no weekend. */
export function moveLabel(date: string, today: string): string {
  const day = noon(date).getUTCDay();
  return date === today && day !== 5 && day !== 6 ? "Move to tomorrow" : "Move to the next working day";
}
