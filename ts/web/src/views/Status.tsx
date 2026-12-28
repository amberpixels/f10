import { timestampDate, type Timestamp } from "@bufbuild/protobuf/wkt";

import type { Ask } from "../../../gen/agents/v1/asks_pb";
import { PhaseStatus, type RunStatus } from "../../../gen/f10/v1/runs_pb";
import { P } from "../api";
import { ago, projectLabel } from "../format";
import { href } from "../router";
import { caller, can } from "../session";
import { openAsks, runs, runsError } from "../store";
import { Checks, Phases, Section, Stopped, TaskLink } from "./common";
import { AskForm, sendAnswer } from "./Inbox";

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
 * groups is the Runs list by project, keeping runs that hold a task or ask
 * something. In a project, waiting runs come before running and stopped ones.
 * Done runs fold apart. Projects with live runs lead, the latest first.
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

/**
 * runAsk is the open ask of the run at checkout root on task. The run carries
 * only the ask's raw text, so the inbox's copy brings the parsed questions.
 */
export function runAsk(open: Ask[] | null, root: string, task: string): Ask | undefined {
  // an ask names a bundle by its first task, as the hook raises it
  const id = task.split("+")[0].toUpperCase();
  if (!root || !id) return undefined;
  return open?.find((a) => (a.labels.task ?? "").toUpperCase() === id && (a.labels.worktree === root || a.labels.main === root));
}

export function RunCard({ status }: { status: RunStatus }) {
  const r = status.run;
  const task = taskOf(status);
  const title = status.shipment?.title;
  const ask = r?.ask ? runAsk(openAsks.value, r.root, task) : undefined;
  const canAnswer = can(caller.value, P.answerAsk);
  // a run with no task is listed only for its ask, which the inbox answers
  const root = r?.root ?? "";
  return (
    <div class={`card run ${r?.ask ? "has-ask" : ""}`}>
      <div class="run-head">
        {task ? (
          <TaskLink task={{ id: task, title }} project={root} />
        ) : (
          <a class="run-link" href="/inbox">
            <strong>{r?.skill || "run"}</strong>
          </a>
        )}
        <Phases status={status} />
        <span class="muted small">{ago(r?.updated)}</span>
      </div>
      {r?.leaf && (
        <div class="muted small">
          at {r.leaf}
          {r.pipeline.length > 0 && r.at > 0 && ` (${r.at}/${r.pipeline.length})`}
        </div>
      )}
      <Stopped status={status} />
      {ask && canAnswer ? (
        <AskForm ask={ask} canAnswer send={sendAnswer} />
      ) : (
        r?.ask && (
          <a class="small" href={href("/inbox")}>
            Answer in the Inbox
          </a>
        )
      )}
      <Checks status={status} />
    </div>
  );
}

const key = (s: RunStatus) => s.run?.session ?? s.shipment?.task;

/** ProjectRuns is one project's runs as a block of another page: the live ones, then the done ones folded. */
export function ProjectRuns({ project }: { project: string }) {
  const g = groups(runs.value ?? []).find((x) => x.project === projectLabel(project));
  return (
    <div class="group" data-block="runs">
      <h3>Runs</h3>
      {!g && <p class="muted small">No runs in this project.</p>}
      {g?.live.map((s) => (
        <RunCard key={key(s)} status={s} />
      ))}
      {g && g.done.length > 0 && (
        <details class="done-fold">
          <summary>{g.done.length} done</summary>
          {g.done.map((s) => (
            <RunCard key={key(s)} status={s} />
          ))}
        </details>
      )}
    </div>
  );
}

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
