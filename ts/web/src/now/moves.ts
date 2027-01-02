import { create } from "@bufbuild/protobuf";
import { useRef } from "preact/hooks";

import type { Ask } from "../../../gen/agents/v1/asks_pb";
import { type Progress, ProgressSchema } from "../../../gen/f10/v1/board_pb";
import type { DayTask } from "../../../gen/f10/v1/day_pb";
import { askKey } from "../agents/drafts";
import { finished, taskId } from "../day";
import { P } from "../api";
import { caller, can } from "../session";
import { askProject, openAsks, ourAsks, sameProject } from "../store";
import { asksYou } from "../task/move";

/** isAbout says an ask is about a task of project, by the task's own id or a member's of the bundle it leads. */
export function isAbout(ask: Ask, t: DayTask, project: string): boolean {
  const about = ask.labels.task?.toLowerCase();
  return !!about && sameProject(askProject(ask), project) && [taskId(t), ...t.members.map((m) => m.task?.id ?? "")].some((id) => id.toLowerCase() === about);
}

/** waiting is this tab's open questions, the oldest first, and null where they are not read or not to be read. */
export function waiting(): Ask[] | null {
  const asks = can(caller.value, P.listAsks) ? ourAsks(openAsks.value) : null;
  const at = (a: Ask) => Number(a.askedAt?.seconds ?? 0n) * 1e3 + (a.askedAt?.nanos ?? 0) / 1e6;
  return asks && [...asks].sort((a, b) => at(a) - at(b));
}

/** outsideAsks counts the tasks, or the runs of none, that ask and are not open in Now. */
export function outsideAsks(asks: Ask[] | null, tasks: DayTask[], project: string): number {
  const rest = (asks ?? []).filter((a) => !tasks.some((t) => !finished(t) && isAbout(a, t, project)));
  return new Set(rest.map((a) => (a.labels.task ? `${askProject(a)} ${a.labels.task.toUpperCase()}` : a.id))).size;
}

// the daemon's own words for both, which its next read of Now gives
const ASKING = { mover: "person", viewer: true, who: "", move: "answer the question" };
const ANSWERED = { mover: "agent", viewer: false, who: "", move: "takes your answer" };
const moving = (t: DayTask, o: Partial<Progress>): DayTask => ({ ...t, progress: { ...(t.progress ?? create(ProgressSchema)), ...o } });

/**
 * useMoves is the tasks with their moves as the open questions have them. The
 * questions are read apart from Now, so for a second or more one can be newer
 * than the other. A task with an open question is on the person's move, and one
 * whose question closed since Now was read is its agent's.
 */
export function useMoves(tasks: DayTask[], project: string): DayTask[] {
  const asks = waiting();
  const before = useRef<Ask[]>([]);
  // by the very move that was read: the next read brings another, which speaks for itself
  const closed = useRef(new WeakSet<Progress>());
  if (!asks) return tasks;
  const open = new Set(asks.map(askKey));
  for (const a of before.current) {
    if (open.has(askKey(a))) continue;
    for (const t of tasks) if (asksYou(t.progress) && isAbout(a, t, project)) closed.current.add(t.progress!);
  }
  before.current = asks;
  return tasks.map((t) => {
    if (finished(t)) return t;
    if (asks.some((a) => isAbout(a, t, project))) return asksYou(t.progress) ? t : moving(t, ASKING);
    return t.progress && closed.current.has(t.progress) ? moving(t, ANSWERED) : t;
  });
}
