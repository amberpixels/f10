import { signal } from "@preact/signals";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";

import type { Agent, Workspace } from "../../gen/agents/v1/agents_pb";
import type { Ask } from "../../gen/agents/v1/asks_pb";
import type { KnownProject } from "../../gen/f10/v1/projects_pb";
import type { RunStatus } from "../../gen/f10/v1/runs_pb";
import type { ListServicesResponse } from "../../gen/f10/v1/services_pb";
import type { Event, FollowedSource } from "../../gen/f10/v1/events_pb";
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

/**
 * The project this tab was opened for by a link that names one, as the
 * dashboard command's does. While it is set the pages offer no other
 * project. It lives in the tab's own storage, apart from the project last
 * opened, so a later session with no project in its link is not bound.
 */
const BOUND_KEY = "f10.bound";

function storedBound(): string {
  try {
    return sessionStorage.getItem(BOUND_KEY) ?? "";
  } catch {
    return "";
  }
}

export const bound = signal(storedBound());

export function bind(id: string) {
  bound.value = id;
  try {
    sessionStorage.setItem(BOUND_KEY, id);
  } catch {
    // bound for this visit only
  }
}

/** inBound reports a checkout, a worktree or a project id of the tab's project, and anything in a tab bound to none. */
export function inBound(root: string): boolean {
  return !bound.value || projectLabel(root) === projectLabel(bound.value);
}

/**
 * The services of the project last read: the Servers page's list, the
 * Day's chips, and whether the Servers tab is shown at all.
 */
export const servers = signal<{ project: string; res: ListServicesResponse | null; error: string } | null>(null);
/** serversChanged moves when a service of some project reached a state. */
export const serversChanged = signal(0);

let serversAsked = 0;

/** refreshServers reads proj's services. A read that an older one overtakes is dropped. */
export async function refreshServers(proj = project.value) {
  if (!proj.trim() || !can(caller.value, P.listServices)) return;
  const mine = ++serversAsked;
  try {
    const res = await api.services.listServices({ project: proj });
    if (mine === serversAsked) servers.value = { project: proj, res, error: "" };
  } catch (e) {
    // a list already shown stays: one failed read must not blank the page
    const was = servers.value?.project === proj ? (servers.value?.res ?? null) : null;
    if (mine === serversAsked) servers.value = { project: proj, res: was, error: message(e) };
  }
}

/** hasServers says the project last read declares a service or ran one, which is when the tab is worth showing. */
export function hasServers(): boolean {
  const res = servers.value?.res;
  return !!res && (res.declared.length > 0 || res.runs.length > 0 || res.shared.length > 0);
}

/** Whether the changes page shows everyone's entries or the reader's own, kept across visits. */
const EVERYONE_KEY = "f10.changes.everyone";

function storedEveryone(): boolean {
  try {
    return localStorage.getItem(EVERYONE_KEY) === "1";
  } catch {
    return false;
  }
}

export const everyone = signal(storedEveryone());

export function setEveryone(on: boolean) {
  everyone.value = on;
  try {
    localStorage.setItem(EVERYONE_KEY, on ? "1" : "0");
  } catch {
    // kept for this visit only
  }
}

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

/**
 * boardChanged counts the rows that move what the saved board says: a
 * request or a tracker status the daemon read as changed, a watcher's
 * report, and a sign-off somebody recorded. A page showing board rows reads the saved board again on it.
 */
export const boardChanged = signal(0);

/** The kinds that count for boardChanged. */
const BOARD_KINDS = new Set(["request_changed", "task_status_changed", "watch_reported", "task_signoff"]);

/**
 * following is the project of the page now up, when that page shows tasks:
 * the home, the Day or a task. The daemon reads the host and the tracker
 * for it only while the page keeps saying so.
 */
export const following = signal("");

/** How fresh the daemon's reads of the followed project are, host then tracker. */
export const sources = signal<FollowedSource[]>([]);

/** How often a visible page says it is open: well inside the daemon's hold. */
export const FOLLOW_MS = 20_000;

/**
 * follow tells the daemon the page is open on the followed project, and
 * keeps what it says of its sources. A hidden page says nothing, so the
 * daemon stops reading for it.
 */
export async function follow() {
  const proj = following.value;
  if (!proj.trim() || document.visibilityState !== "visible" || !can(caller.value, P.follow)) return;
  try {
    const res = await api.events.follow({ project: proj });
    if (following.value === proj) sources.value = res.sources;
  } catch {
    // the next call tries again, and the page shows what it last read
  }
}

/** failing says a source's facts are older than its last try: it failed, or its rate limit holds the reads. */
export function failing(s: FollowedSource | undefined): boolean {
  return !!s && (s.error !== "" || !!s.limitedUntil);
}

/** sourceOf is the followed project's source of that name, undefined before the daemon answered. */
export function sourceOf(name: "host" | "tracker"): FollowedSource | undefined {
  return sources.value.find((s) => s.name === name);
}

const later = debounced(1000, (key) => {
  if (key === "day") dayChanged.value++;
  else if (key === "board") boardChanged.value++;
  else if (key === "asks") void refreshAsks();
  else if (key === "agents") void refreshAgents();
  else if (key === "servers") {
    serversChanged.value++;
    void refreshServers();
  }
  else void refreshRuns();
});

/** onEvent refetches what an event changed, rather than folding it in. */
export function onEvent(e: Event) {
  if (e.kind.startsWith("ask_")) {
    later("asks");
    if (e.payload.case === "askRaised" && e.payload.value.ask) {
      const ask = e.payload.value.ask;
      const where = ask.labels.main || ask.labels.worktree || ask.labels.project || "";
      // a tab opened for one project says nothing of another's ask, which its inbox does not list
      if (inBound(where)) void notifyAsk(ask, taskTitle(where, ask.labels.task ?? ""));
    }
  }
  // a hidden or returned candidate changes the pool the Day's pages draw
  if (e.kind.startsWith("day_") || e.kind === "candidate_marked") later("day");
  if (BOARD_KINDS.has(e.kind)) later("board");
  if (e.kind === "service_changed") later("servers");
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
    if (document.visibilityState !== "visible") return;
    reload();
    void follow();
  };
  document.addEventListener("visibilitychange", onVisible);
  // said at once when the page or its project changes, then at the interval
  const unfollow = following.subscribe((proj) => {
    sources.value = [];
    if (proj) void follow();
  });
  // the Servers tab and the Day's chips read the project's services once it is known
  const unserve = project.subscribe(() => void refreshServers());
  const beat = setInterval(() => void follow(), FOLLOW_MS);
  return () => {
    ctl.abort();
    unfollow();
    unserve();
    clearInterval(beat);
    document.removeEventListener("visibilitychange", onVisible);
  };
}
