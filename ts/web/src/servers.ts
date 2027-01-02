import { timestampMs } from "@bufbuild/protobuf/wkt";

import { type ListServicesResponse, ServiceState, type ServiceRun } from "../../gen/f10/v1/services_pb";
import type { TaskRef } from "../../gen/f10/v1/tasks_pb";
import { ago } from "./format";
import type { IconName } from "./kit/Icon";
import type { Tone } from "./kit/Tag";
import { cap } from "./task/progress";
import { hrefTo } from "./store";

/** A Group is one task's services, in the order the daemon lists them. */
export type Group = { task: TaskRef | undefined; rows: ServiceRun[] };

/** groupRuns puts the tasks' runs under their tasks, a task where its first run is. */
export function groupRuns(runs: ServiceRun[]): Group[] {
  const out: Group[] = [];
  for (const r of runs) {
    const id = r.task?.id ?? "";
    const g = out.find((x) => (x.task?.id ?? "") === id);
    if (g) g.rows.push(r);
    else out.push({ task: r.task, rows: [r] });
  }
  return out;
}

/** What a state's tag shows. No tone is muted: it says nothing about how it went. */
type StateTag = { word: string; tone?: Tone; icon: IconName };

const STATES: Record<number, StateTag> = {
  [ServiceState.NOT_STARTED]: { word: "Not started", icon: "idle" },
  [ServiceState.STARTING]: { word: "Starting", tone: "agent", icon: "run" },
  [ServiceState.READY]: { word: "Ready", tone: "ok", icon: "check" },
  [ServiceState.STOPPED]: { word: "Stopped", icon: "stop" },
  [ServiceState.GONE]: { word: "Gone", icon: "warn" },
};

/** failed says the command ended by itself with an error. */
const failed = (r: ServiceRun) => r.state === ServiceState.EXITED && r.exitCode !== 0;

/** stateTag is a run's state in a word, with its colour and icon. An exit says its code. */
export function stateTag(r: ServiceRun): StateTag {
  if (r.state !== ServiceState.EXITED) return STATES[r.state] ?? { word: "Unknown", icon: "idle" };
  const word = `Exited with ${r.exitCode}`;
  return failed(r) ? { word, tone: "bad", icon: "cross" } : { word, icon: "stop" };
}

// the daemon says how the start was asked for, and names nobody
const BY: Record<string, string> = { agent: "by an agent", person: "by you", dashboard: "from f10 web" };

/** whoWhen is who started a run and when, and when it ended. It never says who ended it: the daemon does not know. */
export function whoWhen(r: ServiceRun, now = Date.now()): string {
  if (!r.run) return "";
  const by = r.startedBy && (BY[r.startedBy] ?? `by ${r.startedBy}`);
  const started = ago(r.startedAt, now);
  if (up(r) && by) return cap([by, started].filter(Boolean).join(", "));
  const ended = r.state === ServiceState.EXITED || r.state === ServiceState.STOPPED ? ago(r.stateAt, now) : "";
  // a server that is gone keeps the time of its last known state, which is not when it went
  const start = by || started ? ["Started", by, started].filter(Boolean).join(" ") : "";
  return cap([start, ended && `ended ${ended}`].filter(Boolean).join(", "));
}

/** countLine is the page's line: what is up, what failed, and what f10 did not start. Its first number is the row's in the sidebar. */
export function countLine(res: ListServicesResponse): string {
  const runs = [...res.runs, ...res.shared];
  const n = runs.filter(up).length;
  const bad = runs.filter(failed).length;
  const out = res.outside.length;
  if (runs.length + out === 0) return "";
  const line = `${n === 0 ? "None is" : n === 1 ? "1 is" : `${n} are`} up${bad ? `, ${bad} stopped with an error` : ""}.`;
  return out ? `${line} ${out} ${out === 1 ? "was" : "were"} started outside f10.` : line;
}

/** A Picked names one server: its task's id, empty for one every task shares, and its name. */
export type Picked = { task: string; service: string };

/** pickedOf is what a run is named by. */
export const pickedOf = (r: ServiceRun): Picked => ({ task: r.task?.id ?? "", service: r.service });

/** isPicked says r is the server p names. */
export function isPicked(p: Picked | null, r: ServiceRun): boolean {
  return !!p && p.service === r.service && p.task.toLowerCase() === (r.task?.id ?? "").toLowerCase();
}

/** pickedIn is the server whose log an address opens. */
export function pickedIn(q: URLSearchParams): Picked | null {
  const service = q.get("s");
  return service ? { service, task: q.get("t") ?? "" } : null;
}

/** logHref is the Apps page with a server's log open, or with none. */
export function logHref(project: string, p: Picked | null): string {
  return hrefTo(project, { page: "apps" }, { s: p?.service, t: p?.task }) ?? "/";
}

/** said is the daemon's reason as the page shows it. A name that opens it keeps its case, because a service's is lowercase. */
export const said = (reason: string, service: string) =>
  reason.startsWith(`${service} `) || reason.startsWith(`${service}:`) ? reason : cap(reason);

const at = (r: ServiceRun) => (r.stateAt ? timestampMs(r.stateAt) : 0);

/**
 * newest is the run a row draws after an action. It is the action's own
 * answer until the list has caught up. before is the run the action was
 * asked on, and a list that still holds it is an old one.
 */
export function newest(listed: ServiceRun, answer: ServiceRun | null, before: string): ServiceRun {
  if (!answer) return listed;
  const old = listed.run === answer.run ? at(listed) < at(answer) : listed.run === before;
  // the answer calls every server declared, and only the list knows
  return old ? { ...answer, declared: listed.declared } : listed;
}

/** up says the service's command runs, ready or not. */
export function up(r: ServiceRun): boolean {
  return r.state === ServiceState.STARTING || r.state === ServiceState.READY;
}

/**
 * addressOf is a service's address as this browser reaches it. The daemon
 * gives the address on its own machine, which another device reaches by
 * the host the page was loaded from.
 */
export function addressOf(url: string, host = location.hostname): string {
  if (!url) return "";
  const local = host === "localhost" || host === "127.0.0.1" || host === "[::1]" || host === "";
  return local ? url : url.replace("//localhost:", `//${host}:`);
}

/** hostOf is an address as a person reads it: the host and the port. */
export const hostOf = (url: string) => addressOf(url).replace(/^https?:\/\//, "").replace(/\/$/, "");

/** LOG_MAX is the most log text the page keeps: the newest end of it. */
export const LOG_MAX = 400_000;

/** appendLog adds a piece to the text kept, dropping whole lines from the start past max. */
export function appendLog(text: string, piece: string, max = LOG_MAX): string {
  const all = text + piece;
  if (all.length <= max) return all;
  const cut = all.indexOf("\n", all.length - max);
  return cut < 0 ? all.slice(all.length - max) : all.slice(cut + 1);
}
