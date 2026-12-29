import { timestampDate } from "@bufbuild/protobuf/wkt";
import { useEffect, useState } from "preact/hooks";

import { AgentStatus, type Agent, type Workspace } from "../../../gen/agents/v1/agents_pb";
import type { Ask } from "../../../gen/agents/v1/asks_pb";
import type { RunStatus } from "../../../gen/f10/v1/runs_pb";
import { P } from "../api";
import { isWorktree, projectLabel } from "../format";
import { caller, can } from "../session";
import { agents, agentsError, api, openAsks, ours, project, refreshAgents, runs, workspaces } from "../store";
import { Section, TaskLink } from "./common";
import { useUnsent } from "../unsent";
import { useForm } from "./Start";
import { runState, taskOf } from "./runs";

export type AgentRow = {
  name: string;
  label: string;
  /** the checkout the agent's workspace shows, empty for none */
  root: string;
  /** blocked when an open ask waits on it, else the multiplexer's word */
  status: string;
  /** the task a worktree's live run holds, empty for none */
  task: string;
  /** an agent in a project's main checkout: the session tasks start from */
  main: boolean;
};

export type AgentGroup = { project: string; rows: AgentRow[] };

const rank: Record<string, number> = { blocked: 1, working: 2, idle: 3, done: 4 };
const busy = (r: AgentRow) => r.status === "blocked" || r.status === "working";

/**
 * taskIn is the task a worktree's run holds, the newest live run first. A
 * main checkout gets none: every session run there carries its root, and an
 * agent names no session to tell its own run from the others.
 */
function taskIn(root: string, list: RunStatus[]): string {
  if (!isWorktree(root)) return "";
  const at = (s: RunStatus) => (s.run?.updated ? timestampDate(s.run.updated).getTime() : 0);
  const held = list
    .filter((s) => s.run?.root === root && taskOf(s))
    .sort((a, b) => Number(runState(a) === "done") - Number(runState(b) === "done") || at(b) - at(a));
  return held[0] ? taskOf(held[0]) : "";
}

/** agentRows is every agent by project: projects with a busy agent first, main sessions first in each. */
export function agentRows(list: Agent[], spaces: Workspace[], runList: RunStatus[], asks: Ask[]): AgentGroup[] {
  const space = new Map(spaces.map((w) => [w.id, w]));
  const asking = new Set(asks.map((a) => a.agent));
  const by = new Map<string, AgentRow[]>();
  for (const a of list) {
    const w = space.get(a.workspaceId);
    const root = w?.path ?? "";
    const row: AgentRow = {
      name: a.name,
      label: w?.label || a.name,
      root,
      status: asking.has(a.name) ? "blocked" : (AgentStatus[a.status]?.toLowerCase() ?? "unknown"),
      task: taskIn(root, runList),
      main: root !== "" && !isWorktree(root),
    };
    const key = projectLabel(root) || "no checkout";
    by.set(key, [...(by.get(key) ?? []), row]);
  }
  const order = (r: AgentRow) => (r.main ? 0 : (rank[r.status] ?? 5));
  return [...by.entries()]
    .map(([project, rows]) => ({ project, rows: rows.sort((a, b) => order(a) - order(b)) }))
    .sort(
      (a, b) =>
        Number(b.rows.some(busy)) - Number(a.rows.some(busy)) || a.project.localeCompare(b.project),
    );
}

export function SendText({ name }: { name: string }) {
  const [text, setText] = useState("");
  const f = useForm();
  useUnsent(!!text.trim());
  return (
    <form
      class="send"
      onSubmit={(e) => {
        e.preventDefault();
        void f.run(async () => {
          await api.agents.sendText({ name, text, submit: true });
          setText("");
          return "Sent.";
        });
      }}
    >
      <input
        value={text}
        onInput={(e) => setText((e.target as HTMLInputElement).value)}
        placeholder="Tell this agent"
        aria-label={`Text for ${name}`}
      />
      <button type="submit" disabled={f.busy || !text.trim()}>
        {f.busy ? "Sending…" : "Send"}
      </button>
      {f.error && <p class="error">{f.error}</p>}
      {f.done && <p class="ok">{f.done}</p>}
    </form>
  );
}

export function AgentCard({ row, canSend }: { row: AgentRow; canSend: boolean }) {
  return (
    <div class={`card agent ${row.status === "blocked" ? "has-ask" : ""}`}>
      <div class="run-head">
        <strong>{row.label}</strong>
        {row.main && <span class="tag">main session</span>}
        <span class={`tag agent-${row.status}`}>{row.status}</span>
      </div>
      {row.task ? (
        <TaskLink task={{ id: row.task }} project={row.root} />
      ) : (
        !row.main && <p class="muted small">no task</p>
      )}
      {canSend && <SendText name={row.name} />}
    </div>
  );
}

/** ourAgents is the agents this tab lists, the project's own first, and null until they are read. The tab's count counts them. */
export function ourAgents(): AgentGroup[] | null {
  if (!agents.value) return null;
  const own = projectLabel(project.value);
  return agentRows(agents.value, workspaces.value, runs.value ?? [], openAsks.value ?? [])
    .map((g) => ({ ...g, rows: g.rows.filter((r) => ours(r.root)) }))
    .filter((g) => g.rows.length > 0)
    .sort((a, b) => Number(b.project === own) - Number(a.project === own));
}

// an agent's idle or working status raises no event, so the screen polls
const pollMs = 10_000;

export function Agents() {
  useEffect(() => {
    void refreshAgents();
    const t = setInterval(() => void refreshAgents(), pollMs);
    return () => clearInterval(t);
  }, []);
  const canSend = can(caller.value, P.sendText);
  const shown = ourAgents();
  return (
    <Section title="Agents">
      {agentsError.value && <p class="error">{agentsError.value}</p>}
      {!shown && !agentsError.value && <p class="muted">Loading…</p>}
      {shown?.length === 0 && <p class="muted">No agent is running.</p>}
      {shown?.map((g) => (
        <div key={g.project} class="group">
          <h3>{g.project}</h3>
          {g.rows.map((r) => (
            <AgentCard key={r.name} row={r} canSend={canSend} />
          ))}
        </div>
      ))}
    </Section>
  );
}
