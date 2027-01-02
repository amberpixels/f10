import type { DayTask } from "../../../gen/f10/v1/day_pb";
import { finished, planned } from "../day";
import { keyOf } from "../task/action";
import { asksYou, reviewsAgain, waitsInPane } from "../task/move";
import { sideOf } from "../task/progress";

/** What the person may do to a task from here. */
export type May = { answer?: boolean; forward?: boolean; start?: boolean; finish?: boolean };

/** The one thing a task's key does. */
export type TaskAction =
  | { kind: "answer"; label: string }
  | { kind: "start"; label: string }
  | { kind: "send"; label: string; command: string }
  /** merges says a request is open, so the finish merges it. */
  | { kind: "finish"; label: string; merges: boolean };

/**
 * actionOf is the key a task of Now gets, undefined for none. asked says
 * an open question about it is known. While its agent asks, nothing else is
 * offered: a command sent then would be taken as the answer. The same holds
 * for an agent that waits in its terminal, and with no agent nothing is sent.
 */
export function actionOf(t: DayTask, may: May, asked: boolean): TaskAction | undefined {
  const p = t.progress;
  if (finished(t) || !planned(t)) return undefined;
  if (asked) return may.answer ? { kind: "answer", label: "Answer" } : undefined;
  if (asksYou(p) || waitsInPane(p) || p?.mover === "agent" || p?.mover === "daemon") return undefined;
  const sends = may.forward && t.agentHere !== false;
  if (t.settle && t.agentHere !== false) return may.forward ? { kind: "send", label: "Let agent fix it", command: t.settle } : undefined;
  if (sideOf(p, true) !== "you") return undefined;

  const command = t.next?.command || t.review;
  const merges = t.pr?.state.toLowerCase() === "open";
  const again = p!.round > 1 || reviewsAgain(p);
  const key = keyOf(command, { step: p!.step, open: merges, again });
  switch (key?.kind) {
    case "finish":
      return may.finish ? { kind: "finish", label: key.label, merges } : undefined;
    case "start":
      return may.start ? { kind: "start", label: key.label } : undefined;
    case "forward":
      return sends ? { kind: "send", label: key.label, command } : undefined;
    default:
      return undefined;
  }
}

/** nextOf is the first task on the reader's move. except are the ones that already stand elsewhere. */
export function nextOf(tasks: DayTask[], except: DayTask[] = []): DayTask | undefined {
  return tasks.find((t) => planned(t) && !except.includes(t) && sideOf(t.progress, true) === "you");
}

/** moveKey changes when a task's move does. */
export function moveKey(t: DayTask): string {
  const p = t.progress;
  return JSON.stringify([p?.step, p?.round, p?.mover, p?.who, p?.move, t.settle, t.next?.command]);
}

/** What an agent can fix, by what holds the task. */
const FIXES: Record<string, string> = {
  findings: "Its review left open findings",
  "changes-requested": "A reviewer asked for changes",
  conflict: "It conflicts with its base",
  behind: "It is behind its base",
  "checks-red": "Its checks failed",
};

/** fixLine says what "Let agent fix it" fixes, "" where the move says it or nothing is to fix. */
export function fixLine(t: DayTask): string {
  const p = t.progress;
  const hold = t.settle && p?.holds.find((h) => Object.hasOwn(FIXES, h));
  if (!p || !hold) return "";
  return p.about?.hold === hold ? "" : `${FIXES[hold]}, and an agent can fix that`;
}
