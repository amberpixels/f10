import type { ComponentChildren } from "preact";

import type { DayTask } from "../../../gen/f10/v1/day_pb";
import { ServiceState } from "../../../gen/f10/v1/services_pb";
import { finished, missedLine, planned, shortDate, taskId, windowLine } from "../day";
import { ago, dayWord } from "../format";
import { addressOf, hostOf, up } from "../servers";
import { serversOf } from "../store";
import { ExternalLink, landedWord, PrLink, TaskLink } from "../task/links";
import { NoteText } from "../task/NoteText";
import { cap } from "../task/progress";
import type { Line } from "../task/TaskRow";
import { fixLine } from "./action";

/** The groups the daemon reads from the facts. The list's own groups say the same. */
const FACT_GROUPS = new Set(["merge now", "settle first", "waiting", "in progress"]);

/** ownGroup is a task's group where somebody named it, "" for one read from the facts. */
export function ownGroup(t: DayTask): string {
  return FACT_GROUPS.has(t.group.trim().toLowerCase()) ? "" : t.group.trim();
}

const join = (parts: ComponentChildren[], by = ", ") => parts.flatMap((p, i) => (i > 0 ? [by, p] : [p]));

/** serversUp is the task's servers that are up, each a link to it once it is ready. */
export function serversUp(task: string): ComponentChildren[] {
  const res = serversOf();
  const mine = (id?: string) => !!id && id.toLowerCase() === task.toLowerCase();
  const runs = (res?.runs ?? []).filter((r) => mine(r.task?.id) && up(r));
  const outside = (res?.outside ?? []).filter((o) => mine(o.task?.id));
  return [
    ...runs.map((r) => {
      // before it is ready its address answers nothing
      if (r.state !== ServiceState.READY) return `${r.service} is starting`;
      if (!r.url) return r.service;
      return <ExternalLink key={r.service} href={addressOf(r.url)} icon="server" name={r.service} label={`${r.service}, a server of ${task}`} />;
    }),
    ...outside.map((o) => (
      <span key={o.url}>
        <ExternalLink href={addressOf(o.url)} icon="server" name={hostOf(o.url)} /> started outside f10
      </span>
    )),
  ];
}

export type LineContext = {
  project: string;
  now: number;
  /** landed are the ids of the listed tasks that landed, in upper case. */
  landed: Set<string>;
  /** saved says the task is in a saved Day, which was about one date. Only there it can have a time to land in. */
  saved?: boolean;
  /** today says the list is read on a working day, where a task can have a time to land in too. */
  today?: boolean;
  /** why is the reason a group gives, by its name. */
  why?: (group: string) => string | undefined;
  /** noted leaves the group and the note out, where they stand apart. */
  noted?: boolean;
};

/** rowLines is what a task's row says under its move, in the design's order. */
export function rowLines(t: DayTask, o: LineContext): Line[] {
  const out: Line[] = [];
  const add = (text: ComponentChildren, tone?: Line["tone"]) => text && out.push({ text, tone });
  const p = t.progress;
  const open = planned(t);
  const link = (task: { id: string; title?: string }) => <TaskLink key={task.id} task={task} project={o.project} inline />;

  if (finished(t)) add(t.landedAt && `${landedWord(t.pr)} ${ago(t.landedAt, o.now)}`);
  else if (!open) add("Its request was closed without a merge", "warn");
  if (open) {
    add(fixLine(t), "text");
    // a task the move names, or one that landed, is said already
    const move = p?.move.toUpperCase() ?? "";
    const after = t.after.filter((a) => !o.landed.has(a.id.toUpperCase()) && !move.split(/[^A-Z0-9#-]+/).includes(a.id.toUpperCase()));
    if (after.length > 0) add(<>After {join(after.map(link))}</>);
    if (o.today && t.windowMissed) add(missedLine(t.window), "warn");
    else {
      const w = windowLine(o.saved || o.today ? t.window : undefined, o.now);
      add(w.text, w.warn ? "warn" : undefined);
    }
    const must = o.saved ? t.must && "Must be done this day" : o.today && (t.mustSince ? `Had to be done on ${shortDate(t.mustSince)}` : t.must && "Must be done today");
    add([must, t.alone && "Deploys alone", t.takenOver && "Taken over from a teammate"].filter(Boolean).join(". "), "text");
    if (!p && (t.stage || t.next?.text)) add(cap([t.stage, t.next?.text].filter(Boolean).join(", ")));
  }
  if (o.today && t.leftOverSince) add(`Left over since ${shortDate(t.leftOverSince)}`);
  if (open && t.untouched && t.movedAt) add(`Nothing happened since ${dayWord(t.movedAt, o.now)}`);
  const c = o.saved || o.today ? t.carried : undefined;
  if (c) {
    const then = [c.stage, c.next].filter(Boolean).join(", ");
    add(`${o.saved ? "Moved from" : "Put off on"} ${shortDate(c.from)}${c.reason && `: ${c.reason}`}${then && ` (then ${then})`}`);
  }
  if (!o.noted) {
    const note = t.noteOutdated ? "" : t.note;
    const group = ownGroup(t);
    const named = cap([group, group && o.why?.(t.group)].filter(Boolean).join(": "));
    add(note ? <NoteText text={[named, note].filter(Boolean).join(". ")} project={o.project} own={taskId(t)} /> : named, "text");
  }
  if (p && p.parts.length > 0) add(<>Merged before: {join(p.parts.map((x) => <PrLink key={x.number} pr={{ number: x.number, url: x.url }} />), " ")}</>);
  if (p?.left && p.move !== p.left) add(`Left: ${p.left}`);
  const servers = open ? serversUp(taskId(t)) : [];
  if (servers.length > 0) add(<>Running: {join(servers)}</>);
  return out;
}
