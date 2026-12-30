import { computed, signal } from "@preact/signals";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";

import type { Agent, Workspace } from "../../gen/agents/v1/agents_pb";
import type { Ask } from "../../gen/agents/v1/asks_pb";
import type { KnownProject } from "../../gen/f10/v1/projects_pb";
import type { ListSkillRunsResponse, RunStatus } from "../../gen/f10/v1/runs_pb";
import type { ListServicesResponse } from "../../gen/f10/v1/services_pb";
import type { Event, FollowedSource } from "../../gen/f10/v1/events_pb";
import { clients, message, P, type Clients } from "./api";
import { mainOf, projectLabel, projectOf, sameProject, startOfToday } from "./format";
import { debounced, runLive, type LiveState } from "./live";
import { notifyAsk } from "./notify";
import { href, projectIn, route } from "./router";
import { caller, can, dropToken, token } from "./session";
import { issueNumber, plainAddress, trackerOf, webAddress } from "./task/address";
import type { PrLike } from "./task/links";
import { leave } from "./unsent";

export const api: Clients = clients(() => token.value, dropToken);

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
/** projectsRead says how the list of projects was read: a session that may not list them has "failed". */
export const projectsRead = signal<"loading" | "ok" | "failed">("loading");

/** The project last opened in any tab, which a new tab starts on. */
const LAST_KEY = "f10.project";
/** This tab's own project, in the tab's own storage, so two tabs can hold two. */
const TAB_KEY = "f10.tab.project";
/** Set in a tab that `f10 web` opened, which is notified of its own project alone. */
const BOUND_KEY = "f10.bound";

export function stored(storage: () => Storage, key: string): string {
  try {
    return storage().getItem(key) ?? "";
  } catch {
    return "";
  }
}

export function store(storage: () => Storage, key: string, value: string) {
  try {
    storage().setItem(key, value);
  } catch {
    // kept for this visit only
  }
}

const tab = () => sessionStorage;
export const browser = () => localStorage;

/** The one project every page of this tab is about: the address's, else the tab's, else the one last opened. */
export const project = signal(
  projectOf(projectIn(route.peek().q) || stored(tab, TAB_KEY) || stored(browser, LAST_KEY)),
);

/** The project this tab moved to and has not read yet. */
let unread = project.peek();

/** setProject moves the tab to a project. */
export function setProject(named: string) {
  const id = projectOf(named);
  unread = id;
  project.value = id;
  store(tab, TAB_KEY, id);
}

/**
 * keepProject remembers the project a tab moved to, for the next new tab. A
 * read calls it, so a mistyped address is not kept. Only the first read
 * counts, or a tab in the background would take the place of the one opened last.
 */
export function keepProject(id: string) {
  if (id !== unread) return;
  unread = "";
  store(browser, LAST_KEY, id);
}

// Before any page draws. The same project under its other name, such as the
// path in an ask's link, moves nothing: the page would start over for it.
route.subscribe(({ q }) => {
  const named = projectIn(q);
  const now = project.peek();
  if (named && !sameProject(named, now)) setProject(named);
  else if (now) store(tab, TAB_KEY, now);
});

export const bound = signal(stored(tab, BOUND_KEY) !== "");

/** bind marks the tab as one that `f10 web` opened. */
export function bind(on = true) {
  bound.value = on;
  store(tab, BOUND_KEY, on ? "1" : "");
}

/** listedAs is the listed project a checkout or an id belongs to. */
export function listedAs(root: string): KnownProject | undefined {
  return projects.value.find((p) => p.id === root) ?? projects.value.find((p) => sameProject(p.id, root));
}

/**
 * ours says whether this tab shows what belongs to root. Something of no
 * listed project shows in every tab: a checkout named apart from its repo
 * matches nothing, and an ask nobody sees leaves its agent waiting.
 */
export function ours(root: string): boolean {
  if (sameProject(root, project.value)) return true;
  return projectsRead.value !== "loading" && !listedAs(root);
}

/** askProject is the checkout an ask's task lives in, which its card is read from. */
export function askProject(ask: Ask): string {
  return ask.labels.main || ask.labels.worktree || ask.labels.project || "";
}

/** ourAsks is the asks this tab's inbox lists, which its count counts. */
export function ourAsks(asks: Ask[] | null): Ask[] | null {
  return asks && asks.filter((a) => ours(askProject(a)));
}

/**
 * The services of the project last read: the Servers page's list, the
 * Day's chips, and whether the Servers tab is shown at all.
 */
export const servers = signal<{ project: string; res: ListServicesResponse | null; error: string } | null>(null);

let serversAsked = 0;

/** refreshServers reads proj's services. A read that an older one overtakes is dropped. */
export async function refreshServers(proj = project.value) {
  if (!proj.trim() || !can(caller.value, P.listServices)) return;
  const mine = ++serversAsked;
  try {
    const res = await api.services.listServices({ project: proj });
    if (mine !== serversAsked) return;
    servers.value = { project: proj, res, error: "" };
    keepProject(proj);
  } catch (e) {
    // a list already shown stays: one failed read must not blank the page
    const was = servers.value?.project === proj ? (servers.value?.res ?? null) : null;
    if (mine === serversAsked) servers.value = { project: proj, res: was, error: message(e) };
  }
}

/** serversOf is the tab's project's services, null until they are read. */
export function serversOf(): ListServicesResponse | null {
  return servers.value?.project === project.value ? servers.value.res : null;
}

/** hasServers says the project declares a service or ran one, which is when the tab is worth showing. */
export function hasServers(): boolean {
  const res = serversOf();
  return !!res && (res.declared.length > 0 || res.runs.length > 0 || res.shared.length > 0);
}

/** The skills started on the project last read, such as an audit, and what can be started. */
export const skills = signal<{ project: string; res: ListSkillRunsResponse } | null>(null);

let skillsAsked = 0;

/** refreshSkills reads proj's started skills. A failed read keeps what is shown: the next one is seconds away. */
export async function refreshSkills(proj = project.value) {
  if (!proj.trim() || !can(caller.value, P.skillRuns)) return;
  const mine = ++skillsAsked;
  try {
    const res = await api.runs.listSkillRuns({ project: proj });
    if (mine === skillsAsked) skills.value = { project: proj, res };
  } catch {
    // an older daemon has no such call
  }
}

/** skillsOf is the tab's project's started skills, null until they are read. */
export function skillsOf(): ListSkillRunsResponse | null {
  return skills.value?.project === project.value ? skills.value.res : null;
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

/**
 * The titles a board or a card brought, so a page that holds an id alone,
 * such as a run or an ask, still draws the name. Keyed by the project's
 * directory name, which a project id and a worktree's path both end in.
 */
const titles = signal(new Map<string, string>());

const titleKey = (proj: string, id: string) => `${projectLabel(proj)}|${id.toUpperCase()}`;

/** Whose task each address is, and what the addresses of a project's issues open with and its ids too. */
const addresses = signal(new Map<string, string>());

/** The requests read so far, by address. */
const requests = signal(new Map<string, PrLike>());

/** linksKnown changes with anything a text's links are drawn from. */
export const linksKnown = computed(() => ({ titles: titles.value, addresses: addresses.value, requests: requests.value }));

/** put is map with entries set, or map itself when they change nothing: a page redraws for a new map. */
function put<V>(map: Map<string, V>, entries: [string, V][]): Map<string, V> {
  const news = entries.filter(([k, v]) => JSON.stringify(map.get(k)) !== JSON.stringify(v));
  return news.length > 0 ? new Map([...map, ...news]) : map;
}

/** rememberTitles keeps the titles of proj's tasks, and where each is in its tracker. */
export function rememberTitles(proj: string, tasks: { id?: string; title?: string; url?: string; apiUrl?: string }[]) {
  const names: [string, string][] = [];
  const places: [string, string][] = [];
  for (const { id, title, url, apiUrl } of tasks) {
    if (!id) continue;
    if (title) names.push([titleKey(proj, id), title]);
    for (const u of [url, apiUrl]) if (webAddress(u)) places.push([titleKey(proj, plainAddress(u!)), id]);
    // one issue's address gives those of all the others
    const n = issueNumber(url ?? "");
    if (n && id.endsWith(`-${n}`)) places.push([titleKey(proj, plainAddress(url!).slice(0, -n.length)), id.slice(0, -n.length)]);
  }
  titles.value = put(titles.value, names);
  addresses.value = put(addresses.value, places);
}

/** rememberRequests keeps the state of each request that was read, for the texts that link it. */
export function rememberRequests(prs: (PrLike | undefined)[]) {
  requests.value = put(
    requests.value,
    prs.flatMap((p) => {
      if (!webAddress(p?.url) || !p?.state) return [];
      const { number, url, state, draft, checks, heldBy, landedOn } = p;
      return [[plainAddress(url!), { number, url, state, draft, checks, heldBy, landedOn }] as [string, PrLike]];
    }),
  );
}

/** requestAt is the request at url as it was last read, undefined for one nobody read. */
export const requestAt = (url: string): PrLike | undefined => requests.value.get(plainAddress(url));

/**
 * taskAt is the id of proj's task at url, "" for none known. words are the
 * link's own: f10 writes a link to a task as its id, or as "ID: title". Any
 * other words may name a page about the task, such as its design.
 */
export function taskAt(proj: string, url: string, words = ""): string {
  // a place in a task, such as a comment, is only in its tracker
  if (new URL(url).hash) return "";
  const at = plainAddress(url);
  const known = addresses.value.get(titleKey(proj, at));
  if (known) return known;
  const n = issueNumber(url);
  const prefix = n && addresses.value.get(titleKey(proj, at.slice(0, -n.length)));
  if (prefix) return prefix + n;
  const id = /^([A-Z][A-Z0-9]*-\d+)(?:: |$)/.exec(words)?.[1] ?? "";
  if (!id || (n ? !id.endsWith(`-${n}`) : !["Notion", "Linear"].includes(trackerOf(url).site))) return "";
  const start = titleKey(proj, id.replace(/\d+$/, ""));
  return [...titles.value.keys()].some((k) => k.startsWith(start)) ? id : "";
}

export function taskTitle(proj: string, id: string): string {
  return titles.value.get(titleKey(proj, id)) ?? "";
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

/** runsKey is what the runs of this tab's project are at, which is what a row's move is read from. */
const runsKey = (list: RunStatus[]) =>
  list
    .flatMap(({ run: r }) => (r && ours(r.root) ? [[r.root, r.task, r.capture, r.plan, r.ship, r.leaf, r.at, r.ask].join(" ")] : []))
    .sort()
    .join("\n");

const asksKey = (list: Ask[]) =>
  (ourAsks(list) ?? [])
    .map((a) => `${a.id} ${a.askedAt?.seconds}`)
    .sort()
    .join("\n");

/**
 * refreshRuns reads the runs. A run that went on or ended moves its task on
 * the saved board, whether or not an event told of it. quiet keeps the list
 * that is shown when nothing moved, since the pages read again with it.
 */
export async function refreshRuns(quiet = false) {
  if (!can(caller.value, P.status)) return;
  try {
    const list = (await api.runs.getRunStatus({ all: true })).runs;
    for (const s of list) {
      if (s.shipment?.task) rememberTitles(s.run?.root ?? "", [{ id: s.shipment.task, title: s.shipment.title }]);
    }
    const moved = runs.value !== null && runsKey(runs.value) !== runsKey(list);
    if (moved) later("board");
    if (moved || !quiet || runs.value === null) runs.value = list;
    runsError.value = "";
  } catch (e) {
    runsError.value = message(e);
  }
}

/** refreshAsks reads the asks, and answers whether it could. One that opened or closed moves its task on the saved board. */
export async function refreshAsks(): Promise<boolean> {
  if (!can(caller.value, P.listAsks)) return false;
  try {
    const since = timestampFromDate(startOfToday());
    const res = await api.asks.listAsks({ answeredSince: since });
    if (openAsks.value !== null && asksKey(openAsks.value) !== asksKey(res.open)) later("board");
    openAsks.value = res.open;
    answeredAsks.value = res.answered;
    asksError.value = "";
    return true;
  } catch (e) {
    asksError.value = message(e);
    return false;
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
  if (!can(caller.value, P.projects)) {
    projectsRead.value = "failed";
    return;
  }
  try {
    projects.value = (await api.projects.listProjects({})).projects;
    projectsRead.value = "ok";
    if (!project.value && projects.value[0]) setProject(projects.value[0].id);
  } catch {
    // the switcher takes a typed project instead
    projectsRead.value = "failed";
  }
}

/** dayChanged counts the rows the stream brought that can change Now, so an open page of it reads itself again. */
export const dayChanged = signal(0);

/**
 * boardChanged counts what moves the saved board: the stream's rows of
 * BOARD_KINDS, and a run or an ask the lists read as moved. A page showing
 * board rows reads the saved board again on it.
 */
export const boardChanged = signal(0);

/** explainsChanged counts the rows of explains that started or ended, on any device. */
export const explainsChanged = signal(0);

/** The kinds that count for boardChanged. */
const BOARD_KINDS = new Set([
  "request_changed",
  "task_status_changed",
  "watch_reported",
  "task_signoff",
  "plan_saved",
  "judge_verdict",
  "review_round_opened",
  "finding_verdict",
]);

/** How fresh the daemon's reads of the tab's project are, host then tracker. */
export const sources = signal<FollowedSource[]>([]);

/** How often a visible page says it is open: well inside the daemon's hold. */
export const FOLLOW_MS = 20_000;

/**
 * follow tells the daemon a page is open on the tab's project, so it reads
 * the host and the tracker for it, and keeps what it says of them. A hidden page says nothing, so the
 * daemon stops reading for it.
 */
export async function follow() {
  const proj = project.value;
  if (!proj.trim() || document.visibilityState !== "visible" || !can(caller.value, P.follow)) return;
  try {
    const res = await api.events.follow({ project: proj });
    if (project.value === proj) sources.value = res.sources;
  } catch {
    // the next call tries again, and the page shows what it last read
  }
}

/** failing says a source's facts are older than its last try: it failed, or its rate limit holds the reads. */
export function failing(s: FollowedSource | undefined): boolean {
  return !!s && (s.error !== "" || !!s.limitedUntil);
}

/** sourceOf is the project's source of that name, undefined before the daemon answered. */
export function sourceOf(name: "host" | "tracker"): FollowedSource | undefined {
  return sources.value.find((s) => s.name === name);
}

const later = debounced(1000, (key) => {
  if (key === "day") dayChanged.value++;
  else if (key === "board") boardChanged.value++;
  else if (key === "asks") void refreshAsks();
  else if (key === "agents") void refreshAgents();
  else if (key === "servers") void refreshServers();
  else if (key === "explains") explainsChanged.value++;
  else void refreshRuns();
});

/** inboxOf is the inbox that lists an ask of root, by the name its tab goes by. */
export function inboxOf(root: string): string {
  return href("/inbox", { p: ours(root) ? project.value : (listedAs(root)?.id ?? mainOf(root)) });
}

/** onEvent refetches what an event changed, rather than folding it in. */
export function onEvent(e: Event) {
  if (e.kind.startsWith("ask_")) {
    later("asks");
    if (e.payload.case === "askRaised" && e.payload.value.ask) {
      const ask = e.payload.value.ask;
      const where = askProject(ask);
      // a tab opened for one project says nothing of another's ask, which its inbox does not list
      if (!bound.value || ours(where)) void notifyAsk(ask, inboxOf(where), taskTitle(where, ask.labels.task ?? ""));
    }
  }
  // a finish takes a task off Now, and a hidden or returned candidate changes
  // the pool beside it. A status the tracker changed counts for the board,
  // which the same pages follow
  if (e.kind.startsWith("now_") || e.kind === "task_finished" || e.kind === "candidate_marked") later("day");
  if (BOARD_KINDS.has(e.kind)) later("board");
  if (e.kind === "service_changed") later("servers");
  if (e.kind === "explain_changed") later("explains");
  later("runs");
  // an agent's runs and asks move with these events, but its idle or
  // working status raises none, so the Agents screen also polls
  later("agents");
}

function reload() {
  void refreshRuns();
  void refreshAsks();
  void refreshAgents();
}

/** start loads every list and follows the event stream until stop. */
export function start(): () => void {
  const ctl = new AbortController();
  void refreshRuns();
  void refreshAsks();
  void refreshAgents();
  void refreshProjects();
  if (can(caller.value, P.events)) {
    void runLive(
      {
        watch: (after, tail, signal) => api.events.watchEvents({ after, tail }, { signal }),
        onEvent,
        onState: (s) => {
          live.value = s;
        },
        onRefused: dropToken,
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
  // the service worker sends a tapped notification's address, which a reload would answer by losing what was typed
  const onTap = (e: MessageEvent) => {
    const to = (e.data as { open?: unknown } | null)?.open;
    if (typeof to === "string" && to.startsWith("/")) leave(to);
  };
  const worker = "serviceWorker" in navigator ? navigator.serviceWorker : undefined;
  worker?.addEventListener("message", onTap);
  // said at once when the project changes, then at the interval
  const unfollow = project.subscribe((proj) => {
    sources.value = [];
    if (proj) void follow();
  });
  // the Servers tab and the Day's chips read the project's services once it is known
  const unserve = project.subscribe(() => void refreshServers());
  const beat = setInterval(() => {
    void follow();
    // a run that timed out or an ask that was dropped may write no event
    if (document.visibilityState !== "visible") return;
    void refreshAsks();
    void refreshRuns(true);
  }, FOLLOW_MS);
  return () => {
    ctl.abort();
    unfollow();
    unserve();
    clearInterval(beat);
    document.removeEventListener("visibilitychange", onVisible);
    worker?.removeEventListener("message", onTap);
  };
}
