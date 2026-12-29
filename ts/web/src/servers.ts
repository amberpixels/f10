import { ServiceState, type ServiceRun } from "../../gen/f10/v1/services_pb";
import type { TaskRef } from "../../gen/f10/v1/tasks_pb";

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

const WORDS: Record<number, string> = {
  [ServiceState.NOT_STARTED]: "not started",
  [ServiceState.STARTING]: "starting",
  [ServiceState.READY]: "ready",
  [ServiceState.EXITED]: "exited",
  [ServiceState.STOPPED]: "stopped",
  [ServiceState.GONE]: "gone",
};

/** stateWord is a run's state in words, an exit with its code. */
export function stateWord(r: ServiceRun): string {
  const word = WORDS[r.state] ?? "unknown";
  return r.state === ServiceState.EXITED ? `${word} (${r.exitCode})` : word;
}

/** stateClass is the class a state's tag takes: the colours the checks use. */
export function stateClass(r: ServiceRun): string {
  if (r.state === ServiceState.READY) return "checks-green";
  if (r.state === ServiceState.STARTING) return "checks-pending";
  if (r.state === ServiceState.EXITED || r.state === ServiceState.GONE) return "checks-red";
  return "";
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

/** LOG_MAX is the most log text the page keeps: the newest end of it. */
export const LOG_MAX = 400_000;

/** appendLog adds a piece to the text kept, dropping whole lines from the start past max. */
export function appendLog(text: string, piece: string, max = LOG_MAX): string {
  const all = text + piece;
  if (all.length <= max) return all;
  const cut = all.indexOf("\n", all.length - max);
  return cut < 0 ? all.slice(all.length - max) : all.slice(cut + 1);
}
