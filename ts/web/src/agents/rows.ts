import { timestampDate } from "@bufbuild/protobuf/wkt";

import { type Agent, AgentStatus, type Workspace } from "../../../gen/agents/v1/agents_pb";
import type { Ask } from "../../../gen/agents/v1/asks_pb";
import type { RunStatus, SkillRun } from "../../../gen/f10/v1/runs_pb";
import { agents, inWorktree, keyOf, nameOf, openAsks, ours, project, runs, skillsOf, workspaces } from "../store";
import type { Side } from "../task/progress";
import { runState, taskOf } from "../views/runs";

export type AgentState = "blocked" | "working" | "done" | "idle" | "unknown";

export type AgentRow = {
  /** The pane the agent runs in. It names the agent on the page, because the host can drop the agent's name for a while. */
  pane: string;
  /** What a message to the agent is addressed to. */
  name: string;
  label: string;
  /** the checkout the agent's workspace shows, empty for none */
  root: string;
  /** blocked when an open ask waits on it, else the multiplexer's word */
  status: AgentState;
  /** the task a worktree's live run holds, empty for none */
  task: string;
  /** an agent in a project's main checkout: the session tasks start from */
  main: boolean;
  /** the skill it was started for, with no task */
  skill?: SkillRun;
  /** the run that holds the task */
  run?: RunStatus;
  /** the question it waits on */
  ask?: Ask;
  /** where an agent outside the page's project is, in words. groupsOf sets it. */
  place?: string;
};

/** The agents of one main checkout. name heads those of no listed project. */
export type AgentGroup = { project: string; name: string; rows: AgentRow[] };

const rank: Record<AgentState, number> = { blocked: 1, working: 2, idle: 3, done: 4, unknown: 5 };
const busy = (r: AgentRow) => r.status === "blocked" || r.status === "working";

const paneOf = (a: Agent) => a.paneId || a.name;

/**
 * runIn is the run a worktree's task has, the newest live one first. A main
 * checkout gets none: every session run there carries its root, and an agent
 * names no session to tell its own run from the others.
 */
function runIn(root: string, list: RunStatus[]): RunStatus | undefined {
  if (!inWorktree(root)) return undefined;
  const at = (s: RunStatus) => (s.run?.updated ? timestampDate(s.run.updated).getTime() : 0);
  return list
    .filter((s) => s.run?.root === root && taskOf(s))
    .sort((a, b) => Number(runState(a) === "done") - Number(runState(b) === "done") || at(b) - at(a))[0];
}

/**
 * askers is the open ask of each agent, by its pane. An ask goes to the agent
 * it names. The host drops that name at times, so else it goes to the agent
 * of its worktree, when only one there can be meant.
 */
function askers(list: Agent[], rootOf: (a: Agent) => string, asks: Ask[]): Map<string, Ask> {
  const out = new Map<string, Ask>();
  for (const ask of asks) {
    let agent = list.find((a) => a.name === ask.agent);
    const tree = ask.labels.worktree ?? "";
    if (!agent && inWorktree(tree)) {
      const there = list.filter((a) => rootOf(a) === tree);
      const unnamed = there.filter((a) => a.name === a.paneId);
      if (there.length === 1) agent = there[0];
      else if (unnamed.length === 1) agent = unnamed[0];
    }
    if (agent) out.set(paneOf(agent), ask);
  }
  return out;
}

function stateOf(s: AgentStatus): AgentState {
  switch (s) {
    case AgentStatus.IDLE:
      return "idle";
    case AgentStatus.WORKING:
      return "working";
    case AgentStatus.DONE:
      return "done";
    default:
      return "unknown";
  }
}

/** agentRows is every agent by project: projects with a busy agent first, main sessions first in each. */
export function agentRows(list: Agent[], spaces: Workspace[], runList: RunStatus[], asks: Ask[], skills: SkillRun[] = []): AgentGroup[] {
  const space = new Map(spaces.map((w) => [w.id, w]));
  const rootOf = (a: Agent) => space.get(a.workspaceId)?.path ?? "";
  const asking = askers(list, rootOf, asks);
  const by = new Map<string, AgentRow[]>();
  for (const a of list) {
    const root = rootOf(a);
    const run = runIn(root, runList);
    const ask = asking.get(paneOf(a));
    const skill = root ? skills.find((s) => s.worktree === root) : undefined;
    const row: AgentRow = {
      pane: paneOf(a),
      name: a.name,
      label: space.get(a.workspaceId)?.label || a.name,
      root,
      status: ask ? "blocked" : stateOf(a.status),
      task: run ? taskOf(run) : "",
      main: root !== "" && !skill && !inWorktree(root),
      skill,
      run,
      ask,
    };
    const key = keyOf(root);
    by.set(key, [...(by.get(key) ?? []), row]);
  }
  const order = (r: AgentRow) => (r.main ? 0 : rank[r.status]);
  return [...by.entries()]
    .map(([project, rows]) => ({ project, name: project ? nameOf(project) : "no checkout", rows: rows.sort((a, b) => order(a) - order(b)) }))
    .sort(
      (a, b) =>
        Number(b.rows.some(busy)) - Number(a.rows.some(busy)) || a.name.localeCompare(b.name),
    );
}

/** ourAgents is the agents this tab lists, the project's own first, and null until they are read. The tab's count counts them. */
export function ourAgents(): AgentGroup[] | null {
  if (!agents.value) return null;
  const own = keyOf(project.value);
  return agentRows(agents.value, workspaces.value, runs.value ?? [], openAsks.value ?? [], skillsOf()?.runs ?? [])
    .map((g) => ({ ...g, rows: g.rows.filter((r) => ours(r.root)) }))
    .filter((g) => g.rows.length > 0)
    .sort((a, b) => Number(b.project === own) - Number(a.project === own));
}

/** What each state is called, and the mark that goes with it. */
export const STATES: Record<AgentState, { title: string; side: Side }> = {
  blocked: { title: "Needs you", side: "you" },
  working: { title: "Working", side: "agent" },
  done: { title: "Done", side: "wait" },
  idle: { title: "Idle", side: "wait" },
  unknown: { title: "No answer", side: "wait" },
};

export type StateGroup = { title: string; side: Side; rows: AgentRow[] };

/** placed is a group's rows with the place of each. A main session gets none, because its title names its project. */
const placed = (g: AgentGroup): AgentRow[] => g.rows.map((r) => (r.main ? r : { ...r, place: `In ${g.name}` }));

/**
 * groupsOf is every agent by what it does, those that need you first. One
 * outside the project is in the group of its state too, or the page's line
 * would count agents that its groups do not show.
 */
export function groupsOf(all: AgentGroup[], proj: string): StateGroup[] {
  const own = keyOf(proj);
  const mine = all.filter((g) => g.project === own).flatMap((g) => g.rows);
  const rest = all.filter((g) => g.project !== own).flatMap(placed);
  const states = (Object.keys(STATES) as AgentState[]).map((s) => ({
    ...STATES[s],
    // the main session last: a task's agent says more about what is going on
    rows: [...mine.filter((r) => r.status === s).sort((a, b) => Number(a.main) - Number(b.main)), ...rest.filter((r) => r.status === s)],
  }));
  return states.filter((g) => g.rows.length > 0);
}
