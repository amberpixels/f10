import { timestampDate, type Timestamp } from "@bufbuild/protobuf/wkt";

import { DayTaskState, type DayTask } from "../../gen/f10/v1/day_pb";
import type { DayWindow } from "../../gen/f10/v1/events_pb";
import { cap } from "./task/progress";

export const taskId = (t: DayTask) => t.task?.id ?? "";
export const finished = (t: DayTask) => t.state === DayTaskState.FINISHED;
export const planned = (t: DayTask) => t.state === DayTaskState.PLANNED || t.state === DayTaskState.UNSPECIFIED;
/** anchor is where a task stands in the page, for a link to it. */
export const anchor = (task: string) => `day-task-${task}`;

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

/** missedLine is a window of an earlier day, which closed with its task open. */
export function missedLine(w: DayWindow | undefined): string {
  if (!w?.end) return "";
  const date = shortDate(dateIn(w.zone, timestampDate(w.end).getTime()));
  return `Missed its time: before ${clock(w.end, w.zone)} on ${date}${w.zone && `, ${zoneWords(w.zone)}`}`;
}

/** backWord is when a task put off is back, "" with no date. The next working day is never given one, because a holiday can move it. */
export function backWord(h: { backOn: string; dayNamed: boolean }): string {
  if (!h.backOn) return "";
  return h.dayNamed ? shortDate(h.backOn) : "the next working day";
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

/** dateIn is the date it is in zone, as YYYY-MM-DD. */
export function dateIn(zone: string, now: number): string {
  const opts: Intl.DateTimeFormatOptions = { year: "numeric", month: "2-digit", day: "2-digit" };
  try {
    return new Intl.DateTimeFormat("en-CA", { ...opts, timeZone: zone || undefined }).format(now);
  } catch {
    return new Intl.DateTimeFormat("en-CA", opts).format(now);
  }
}

/** addDays is the date n days after a YYYY-MM-DD. */
export function addDays(date: string, n: number): string {
  const d = noon(date);
  if (Number.isNaN(d.getTime())) return date;
  d.setUTCDate(d.getUTCDate() + n);
  return d.toISOString().slice(0, 10);
}
