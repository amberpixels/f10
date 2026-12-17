import { timestampDate, type Timestamp } from "@bufbuild/protobuf/wkt";

import { PhaseStatus, type RunStatus } from "../../../gen/f10/v1/runs_pb";
import { ago, projectLabel } from "../format";
import { href } from "../router";
import { runs, runsError } from "../store";
import { Checks, Phases, Section, Stopped } from "./common";

export type RunState = "waiting" | "running" | "stopped" | "done";

const order: Record<RunState, number> = { waiting: 0, running: 1, stopped: 2, done: 3 };

/** taskOf is the task a run holds, "" for a session run with none. */
export function taskOf(s: RunStatus): string {
  return s.run?.task || s.shipment?.task || "";
}

/**
 * runState is where a run stands. A halt mirrors state.Stopped in the CLI:
 * a failed, partial or blocked phase, else a note or a wait.
 */
export function runState(s: RunStatus): RunState {
  const r = s.run;
  if (!r) return "done";
  if (r.ask) return "waiting";
  const phases = [r.capture, r.plan, r.ship];
  const halted = [PhaseStatus.FAILED, PhaseStatus.PARTIAL, PhaseStatus.BLOCKED];
  if (phases.some((p) => halted.includes(p)) || r.note || r.wait) return "stopped";
  if (phases.some((p) => p === PhaseStatus.RUNNING)) return "running";
  const left = phases.filter((p) => p !== PhaseStatus.UPCOMING && p !== PhaseStatus.UNSPECIFIED);
  return left.length === 0 ? "running" : "done";
}

function millis(ts: Timestamp | undefined): number {
  return ts ? timestampDate(ts).getTime() : 0;
}

const newest = (a: RunStatus, b: RunStatus) => millis(b.run?.updated) - millis(a.run?.updated);

export type Group = { project: string; live: RunStatus[]; done: RunStatus[] };

/**
 * groups is the Runs list: runs holding a task, or asking something, by
 * project. Live runs come first in a project, waiting before running before
 * stopped, and its done runs fold apart; projects with live runs lead, the
 * most recently updated first.
 */
export function groups(list: RunStatus[]): Group[] {
  const by = new Map<string, Group>();
  for (const s of list) {
    if (!taskOf(s) && !s.run?.ask) continue;
    const key = projectLabel(s.run?.root ?? "");
    const g = by.get(key) ?? { project: key, live: [], done: [] };
    (runState(s) === "done" ? g.done : g.live).push(s);
    by.set(key, g);
  }
  const latest = (g: Group) => Math.max(0, ...[...g.live, ...g.done].map((s) => millis(s.run?.updated)));
  const out = [...by.values()];
  for (const g of out) {
    g.live.sort((a, b) => order[runState(a)] - order[runState(b)] || newest(a, b));
    g.done.sort(newest);
  }
  return out.sort((a, b) => Number(b.live.length > 0) - Number(a.live.length > 0) || latest(b) - latest(a));
}

export function RunCard({ status }: { status: RunStatus }) {
  const r = status.run;
  const task = taskOf(status);
  const title = status.shipment?.title;
  // a run with no task is listed only for its ask, which the inbox answers
  const to = task ? href("/task", { root: r?.root, t: task }) : "/inbox";
  return (
    <div class={`card run ${r?.ask ? "has-ask" : ""}`}>
      <div class="run-head">
        <a class="run-link" href={to}>
          <strong>{task || r?.skill || "run"}</strong>
        </a>
        <Phases status={status} />
        <span class="muted small">{ago(r?.updated)}</span>
      </div>
      {title && <div class="run-title">{title}</div>}
      {r?.leaf && (
        <div class="muted small">
          at {r.leaf}
          {r.pipeline.length > 0 && r.at > 0 && ` (${r.at}/${r.pipeline.length})`}
        </div>
      )}
      <Stopped status={status} />
      <Checks status={status} />
    </div>
  );
}

const key = (s: RunStatus) => s.run?.session ?? s.shipment?.task;

export function Status() {
  const list = runs.value;
  const shown = list && groups(list);
  return (
    <Section title="Runs">
      {runsError.value && <p class="error">{runsError.value}</p>}
      {list === null && <p class="muted">Loading…</p>}
      {shown?.length === 0 && <p class="muted">No live runs on this machine.</p>}
      {shown?.map((g) => (
        <div key={g.project} class="group">
          <h3>{g.project}</h3>
          {g.live.map((s) => (
            <RunCard key={key(s)} status={s} />
          ))}
          {g.done.length > 0 && (
            <details class="done-fold">
              <summary>{g.done.length} done</summary>
              {g.done.map((s) => (
                <RunCard key={key(s)} status={s} />
              ))}
            </details>
          )}
        </div>
      ))}
    </Section>
  );
}
