import { Code, ConnectError } from "@connectrpc/connect";
import { useEffect, useRef, useState } from "preact/hooks";

import { PrintedSchema } from "../../../gen/f10/v1/caller_pb";
import type { RunStatus, Subtask } from "../../../gen/f10/v1/runs_pb";
import { message, P } from "../api";
import { caller, can } from "../session";
import { api, rememberRequests, rememberTitles, runs } from "../store";

/** RunRead is one answer of the run status, and key names the task it answers for. */
type RunRead = { key: string; status: RunStatus | null; subtasks: Subtask[]; error: string };

/** ownRun is the reply's first run that is the task's own: one that names another task is not. */
export function ownRun(list: RunStatus[], task: string): RunStatus | null {
  const own = (s: RunStatus) => {
    const named = s.shipment?.task || s.run?.task || "";
    return !named || named.toUpperCase() === task.toUpperCase();
  };
  return list.find(own) ?? null;
}

/** warned is what the daemon printed before a call failed, which names the cause its error leaves out. */
function warned(e: unknown): string {
  return ConnectError.from(e)
    .findDetails(PrintedSchema)
    .map((p) => p.stderr.trim())
    .filter(Boolean)
    .join(" ");
}

async function readRun(key: string, project: string, task: string, was: RunRead | null): Promise<RunRead> {
  try {
    const res = await api.runs.getRunStatus({ project, task });
    return { key, status: ownRun(res.runs, task), subtasks: res.subtasks, error: "" };
  } catch (e) {
    // a task with no run is a normal state, which the daemon answers as not found
    if (ConnectError.from(e).code === Code.NotFound) return { key, status: null, subtasks: [], error: "" };
    // a read that failed says nothing about the run, so the one on the page stays
    const kept = was?.key === key ? was : null;
    const error = [message(e), warned(e)].filter(Boolean).join(" · ");
    return { key, status: kept?.status ?? null, subtasks: kept?.subtasks ?? [], error };
  }
}

/**
 * useRun is a task's own run with its gates, null until it is read. It is
 * read again when the run list moves with a live event, and when acted does.
 * With no task it reads nothing.
 */
export function useRun(root: string, task: string, acted = 0): RunRead | null {
  const key = `${root}\n${task}`;
  const [read, setRead] = useState<RunRead | null>(null);
  const tick = runs.value;

  // The run status can take longer than the gap between two live events, so
  // an event never drops the read in flight: it asks for one more after it.
  const flight = useRef({ key: "", busy: false, again: false });
  const last = useRef<RunRead | null>(null);

  useEffect(() => {
    if (!task || !can(caller.value, P.status)) return;
    if (flight.current.busy && flight.current.key === key) {
      flight.current.again = true;
      return;
    }
    const f = { key, busy: true, again: false };
    flight.current = f;
    (async () => {
      do {
        f.again = false;
        const next = await readRun(key, root, task, last.current);
        // another task's page, or none, took the flight over
        if (flight.current !== f) return;
        rememberTitles(root, next.subtasks);
        rememberRequests(next.subtasks.map((s) => ({ url: s.pr, state: s.prState, checks: s.checks, heldBy: s.prHeldBy, landedOn: s.prLandedOn })));
        last.current = next;
        setRead(next);
      } while (f.again);
      f.busy = false;
    })();
  }, [root, task, tick, acted]);

  useEffect(
    () => () => {
      flight.current = { key: "", busy: false, again: false };
    },
    [],
  );

  return read?.key === key ? read : null;
}
