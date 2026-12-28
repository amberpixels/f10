import { signal } from "@preact/signals";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";

import type { Agent, Workspace } from "../../gen/agents/v1/agents_pb";
import type { Ask } from "../../gen/agents/v1/asks_pb";
import type { KnownProject } from "../../gen/f10/v1/projects_pb";
import type { RunStatus } from "../../gen/f10/v1/runs_pb";
import type { Event } from "../../gen/f10/v1/events_pb";
import { clients, message, P, type Clients } from "./api";
import { projectLabel, startOfToday } from "./format";
import { debounced, runLive, type LiveState } from "./live";
import { notifyAsk } from "./notify";
import { caller, can, forgetToken, token } from "./session";

export const api: Clients = clients(() => token.value, forgetToken);

export const runs = signal<RunStatus[] | null>(null);
export const runsError = signal("");
export const openAsks = signal<Ask[] | null>(null);
export const answeredAsks = signal<Ask[]>([]);
export const asksError = signal("");
export const projects = signal<KnownProject[]>([]);
export const live = signal<LiveState>("connecting");
export const agents = signal<Agent[] | null>(null);
export const workspaces = signal<Workspace[]>([]);
export const agentsError = signal("");
/** agentsShown is set while the Agents screen is open, the only reader of agents. */
export const agentsShown = signal(false);

/** The project the home and the changes page show, kept across visits. */
const PROJECT_KEY = "f10.project";

function storedProject(): string {
  try {
    return localStorage.getItem(PROJECT_KEY) ?? "";
  } catch {
    return "";
  }
}

export const project = signal(storedProject());

export function setProject(id: string) {
  project.value = id;
  try {
    localStorage.setItem(PROJECT_KEY, id);
  } catch {
    // kept for this visit only
  }
}

/**
 * The titles a board or a card brought, so a page that holds an id alone,
 * such as a run or an ask, still draws the name. Keyed by the project's
 * directory name, which a project id and a worktree's path both end in.
 */
const titles = signal(new Map<string, string>());

const titleKey = (proj: string, kind: string, id: string | number) =>
  `${projectLabel(proj)}|${kind}|${String(id).toUpperCase()}`;

export function rememberTitles(
  proj: string,
  tasks: { id?: string; title?: string }[],
  prs: { number?: number; title?: string }[] = [],
) {
  const next = new Map(titles.value);
  let changed = false;
  const put = (kind: string, id: string | number | undefined, title: string | undefined) => {
    if (!id || !title) return;
    const k = titleKey(proj, kind, id);
    if (next.get(k) === title) return;
    next.set(k, title);
    changed = true;
  };
  for (const t of tasks) put("task", t.id, t.title);
  for (const p of prs) put("pr", p.number, p.title);
  if (changed) titles.value = next;
}

export function taskTitle(proj: string, id: string): string {
  return titles.value.get(titleKey(proj, "task", id)) ?? "";
}

export function prTitle(proj: string, n: number): string {
  return n ? (titles.value.get(titleKey(proj, "pr", n)) ?? "") : "";
}

/** The home's rows in the order it last drew them, which a demo's next link follows. */
export const homeOrder = signal<{ project: string; ids: string[] }>({ project: "", ids: [] });

/** nextTask is the task after id in the home's order, "" at its end or with no order. */
export function nextTask(proj: string, id: string): string {
  const o = homeOrder.value;
  if (projectLabel(o.project) !== projectLabel(proj)) return "";
  const i = o.ids.findIndex((x) => x.toUpperCase() === id.toUpperCase());
  return i >= 0 ? (o.ids[i + 1] ?? "") : "";
}

export async function refreshRuns() {
  if (!can(caller.value, P.status)) return;
  try {
    const list = (await api.runs.getRunStatus({ all: true })).runs;
    for (const s of list) {
      if (s.shipment?.task) rememberTitles(s.run?.root ?? "", [{ id: s.shipment.task, title: s.shipment.title }]);
    }
    runs.value = list;
    runsError.value = "";
  } catch (e) {
    runsError.value = message(e);
  }
}

export async function refreshAsks() {
  if (!can(caller.value, P.listAsks)) return;
  try {
    const since = timestampFromDate(startOfToday());
    const res = await api.asks.listAsks({ answeredSince: since });
    openAsks.value = res.open;
    answeredAsks.value = res.answered;
    asksError.value = "";
  } catch (e) {
    asksError.value = message(e);
  }
}

export async function refreshAgents() {
  if (!can(caller.value, P.listAgents) || !can(caller.value, P.listWorkspaces)) return;
  try {
    const [a, w] = await Promise.all([api.agents.listAgents({}), api.agents.listWorkspaces({})]);
    agents.value = a.agents;
    workspaces.value = w.workspaces;
    agentsError.value = "";
  } catch (e) {
    agentsError.value = message(e);
  }
}

export async function refreshProjects() {
  if (!can(caller.value, P.projects)) return;
  try {
    projects.value = (await api.projects.listProjects({})).projects;
  } catch {
    // the pickers fall back to a typed project id
  }
}

/** dayChanged counts the Day's rows the stream brought, so an open Day reads itself again. */
export const dayChanged = signal(0);

const later = debounced(1000, (key) => {
  if (key === "day") dayChanged.value++;
  else if (key === "asks") void refreshAsks();
  else if (key === "agents") void refreshAgents();
  else void refreshRuns();
});

/** onEvent refetches what an event changed, rather than folding it in. */
export function onEvent(e: Event) {
  if (e.kind.startsWith("ask_")) {
    later("asks");
    if (e.payload.case === "askRaised" && e.payload.value.ask) {
      const ask = e.payload.value.ask;
      const where = ask.labels.main || ask.labels.worktree || ask.labels.project || "";
      void notifyAsk(ask, taskTitle(where, ask.labels.task ?? ""));
    }
  }
  if (e.kind.startsWith("day_")) later("day");
  later("runs");
  // an agent's runs and asks move with these events, but its idle or
  // working status raises none, so the Agents screen also polls
  if (agentsShown.value) later("agents");
}

function reload() {
  void refreshRuns();
  void refreshAsks();
  if (agentsShown.value) void refreshAgents();
}

/** start loads every list and follows the event stream until stop. */
export function start(): () => void {
  const ctl = new AbortController();
  void refreshRuns();
  void refreshAsks();
  void refreshProjects();
  if (can(caller.value, P.events)) {
    void runLive(
      {
        watch: (after, tail, signal) => api.events.watchEvents({ after, tail }, { signal }),
        onEvent,
        onState: (s) => {
          live.value = s;
        },
        onRefused: forgetToken,
        onReconnect: reload,
      },
      ctl.signal,
    );
  }
  // a phone drops the stream while it sleeps; waking reads the lists again
  const onVisible = () => {
    if (document.visibilityState === "visible") reload();
  };
  document.addEventListener("visibilitychange", onVisible);
  return () => {
    ctl.abort();
    document.removeEventListener("visibilitychange", onVisible);
  };
}
