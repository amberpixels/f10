import { computed, signal } from "@preact/signals";
import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";

import { type Agent, AgentStatus, type Workspace } from "../../gen/agents/v1/agents_pb";
import type { Ask } from "../../gen/agents/v1/asks_pb";
import { type KnownProject, KnownProjectSchema } from "../../gen/f10/v1/projects_pb";
import type { ListSkillRunsResponse, RunStatus } from "../../gen/f10/v1/runs_pb";
import type { ListServicesResponse } from "../../gen/f10/v1/services_pb";
import type { Event, FollowedSource } from "../../gen/f10/v1/events_pb";
import { clients, message, notFound, P, type Clients } from "./api";
import { isPath, isWorktree, mainOf, projectOf, startOfToday } from "./format";
import { debounced, runLive, type LiveState } from "./live";
import { notifyAsk } from "./notify";
import { type Address, type How, type Place, readAddress, writeAddress } from "./places";
import { route } from "./router";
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

/** address is what the open address says. */
export const address = computed<Address>(() => readAddress(route.value.path, route.value.q));

/** What was stored of a project: all that opens it at once, or an id or a path from before names. */
function parsed(text: string): KnownProject | string {
  if (!text.startsWith("{")) return text;
  try {
    const { id, name, slug, checkout } = JSON.parse(text) as Partial<KnownProject>;
    if (checkout) return create(KnownProjectSchema, { id, name, slug, checkout });
  } catch {
    // written by hand, or cut
  }
  return "";
}

const written = ({ id, name, slug, checkout }: KnownProject) => JSON.stringify({ id, name, slug, checkout });

/** Projects the daemon named one by one, which its list does not have, by their checkout. */
const named = signal<ReadonlyMap<string, KnownProject>>(new Map());
/** What the daemon said of a path no project's checkout is at: its main checkout, or "" for none. */
const mains = signal<ReadonlyMap<string, string>>(new Map());

function byCheckout(checkout: string): KnownProject | undefined {
  return projects.value.find((p) => p.checkout === checkout) ?? named.value.get(checkout);
}

function keepNamed(p: KnownProject) {
  if (projects.peek().some((x) => x.checkout === p.checkout)) return;
  named.value = new Map(named.peek()).set(p.checkout, p);
}

/** projectNamed is the checkout of the project an address names, "" until it is known. */
export function projectNamed(name: string): string {
  // a session that gets no names has one project, by the name it typed
  if (address.value.name === name && opening.value.is === "open") return project.value;
  return [...projects.value, ...named.value.values()].find((p) => p.slug === name)?.checkout ?? "";
}

/** askNamed asks the daemon for the project of that name, and gives why there is none. */
export async function askNamed(name: string): Promise<string> {
  try {
    const { project: p } = await api.projects.resolveProject({ project: name });
    if (p) keepNamed(p);
    return p && p.slug === name ? "" : `Several projects are called ${name}.`;
  } catch (e) {
    return notFound(e) ? `No project is called ${name}.` : message(e);
  }
}

/** The paths asked about, each once. */
const asked = new Set<string>();

/** askMain asks the daemon which project a path is in, for a worktree whose name does not say it. */
function askMain(path: string) {
  if (!isPath(path) || asked.has(path) || projectsRead.peek() === "loading" || !can(caller.peek(), P.resolve)) return;
  asked.add(path);
  const say = (main: string) => {
    mains.value = new Map(mains.peek()).set(path, main);
  };
  api.projects.resolveProject({ project: path }).then(
    ({ project: p }) => {
      if (!p) return say("");
      keepNamed(p);
      moveTitles(path, p.checkout);
      say(p.checkout);
    },
    (e) => {
      say("");
      // refreshProjects forgets the answer of one that failed on the way
      if (!notFound(e)) asked.delete(path);
    },
  );
}

/**
 * projectAt is the project a checkout, a worktree or an id belongs to. A
 * worktree is known by its name, <main>.<task>-<slug>, and one named
 * otherwise by asking the daemon once: until then it is of no project.
 */
export function projectAt(root: string): KnownProject | undefined {
  if (!root) return undefined;
  if (!isPath(root)) {
    const of = projects.value.filter((p) => p.id === root);
    return of.length === 1 ? of[0] : undefined;
  }
  const at = byCheckout(root) ?? byCheckout(mainOf(root));
  if (at) return at;
  const main = mains.value.get(root);
  if (main === undefined) askMain(root);
  return main ? byCheckout(main) : undefined;
}

/** keyOf is the main checkout root belongs to, which every page names a project by. */
export const keyOf = (root: string): string => projectAt(root)?.checkout ?? mainOf(root);

/** sameProject says two checkouts are of one project. */
export const sameProject = (a: string, b: string): boolean => !!a && !!b && keyOf(a) === keyOf(b);

/** inWorktree says root is a task's worktree and not a main checkout, whose own name may hold a dot. */
export function inWorktree(root: string): boolean {
  const at = projectAt(root);
  return at && isPath(root) ? at.checkout !== root : isWorktree(root);
}

/** The bare form of a name, as the daemon writes it in an address. */
const bare = (name: string) => name.toLowerCase().replace(/[^\p{L}\p{N}_-]/gu, "-").replace(/^-+|-+$/g, "");

/** calledOf is a project's name on a page: its short one where the plain one is another's too, or two of them would look the same. */
export const calledOf = (p: KnownProject) => (p.name && (!p.slug || p.slug === bare(p.name)) ? p.name : p.slug);

/** nameOf is what the project of root is called on a page. */
export function nameOf(root: string): string {
  const p = projectAt(root);
  return (p && calledOf(p)) || (keyOf(root).split("/").filter(Boolean).pop() ?? root);
}

/**
 * hrefTo is the address of a place in the project of root, undefined while
 * the project has no name here, when a link is plain text. The tab's own
 * project needs none for a section: a token that may not read the projects
 * gets no names.
 */
export function hrefTo(root: string, place: Place, how?: How): string | undefined {
  const slug = projectAt(root)?.slug;
  if (slug) return writeAddress(slug, place, how);
  return !root || root === project.value ? writeAddress("", place, how) : undefined;
}

/** How the address's project stands. The tab keeps the project it had until another one is known. */
export type Opening =
  | { is: "open" }
  | { is: "loading" }
  /** Several projects go by the name. */
  | { is: "which"; name: string; choices: KnownProject[] }
  | { is: "unknown"; name: string }
  | { is: "failed"; error: string };

/** The main checkout every page of this tab is about: the address's, else the tab's, else the one last opened. */
export const project = signal("");
export const opening = signal<Opening>({ is: "open" });

/** The project this tab moved to and has not read yet. */
let unread = "";
/** What the last question about the address's project was, so that an older answer is dropped. */
let settling = 0;
/** An id or a path that was stored before projects had names. */
let old = "";
/** The id of the stored project whose folder is gone. A listed one with it is the same project, moved. */
let gone = "";

/** checking says the daemon is asked whether a stored project still stands. The address waits, because writing it would drop the answer. */
export const checking = signal(false);

/** openProject moves the tab to a project the daemon named. */
export function openProject(p: KnownProject) {
  keepNamed(p);
  move(p.checkout);
  store(tab, TAB_KEY, written(p));
}

/** setProject moves the tab to a project by an id or a path alone, for a session that gets no names. */
export function setProject(ref: string) {
  const key = projectOf(ref);
  move(key);
  store(tab, TAB_KEY, key);
}

function move(key: string) {
  settling++;
  old = "";
  opening.value = { is: "open" };
  if (project.peek() === key) return;
  unread = key;
  project.value = key;
}

/** says tells whether p is what an address names. A longer form of a name is asked about, because it may fit more. */
const says = (p: KnownProject | undefined, a: { name: string; ref: string }) =>
  !!p && (a.name ? p.slug === a.name : a.ref === p.checkout || a.ref === p.slug || mainOf(a.ref) === p.checkout);

/**
 * settle finds the project the address names. One the list has opens at once,
 * and the daemon is asked about any other. sure asks about the open one too,
 * because its name may have become another project's since it was stored.
 */
export async function settle(sure = false): Promise<void> {
  const { name, ref } = address.peek();
  const want = name || ref || old;
  const now = byCheckout(project.peek());
  if (!want) {
    if (opening.peek().is !== "open") opening.value = { is: "open" };
    settling++;
    if (sure && now) await checkStored(now);
    return;
  }
  const at = says(now, { name, ref }) ? now : projects.peek().find((p) => says(p, { name, ref }));
  if (at) {
    openProject(at);
    if (!sure) return;
  } else opening.value = { is: "loading" };
  // before sign-in nothing is asked, and start settles it
  if (!caller.peek()) return;
  if (!can(caller.peek(), P.resolve)) return setProject(want);
  const mine = ++settling;
  if (sure) checking.value = true;
  try {
    const res = await api.projects.resolveProject({ project: want });
    if (mine !== settling) return;
    if (res.project) openProject(res.project);
    else opening.value = { is: "which", name: want, choices: res.choices };
  } catch (e) {
    if (mine !== settling) return;
    // a page that is up stays up: its own reads say what failed
    if (!notFound(e)) return void (at || (opening.value = { is: "failed", error: message(e) }));
    // the project stored last is gone, and the list's first one takes its place
    if (!name && !ref) {
      old = "";
      opening.value = { is: "open" };
      return openFirst();
    }
    opening.value = { is: "unknown", name: want };
  } finally {
    if (sure) checking.value = false;
  }
}

/** checkStored asks about the project a new tab took from the last one, whose folder may have moved or gone since. */
async function checkStored(p: KnownProject) {
  if (!can(caller.peek(), P.resolve)) return;
  const mine = settling;
  checking.value = true;
  try {
    const res = await api.projects.resolveProject({ project: p.checkout });
    if (mine === settling && res.project) openProject(res.project);
  } catch (e) {
    if (mine !== settling || !notFound(e)) return;
    gone = p.id;
    named.value = new Map([...named.peek()].filter(([at]) => at !== p.checkout));
    project.value = "";
    openFirst();
  } finally {
    checking.value = false;
  }
}

function openFirst() {
  const first = projects.peek().find((p) => p.id === gone) ?? projects.peek()[0];
  if (!project.peek() && opening.peek().is === "open" && !old && first) openProject(first);
}

/**
 * keepProject remembers the project a tab moved to, for the next new tab. A
 * read calls it, so a mistyped address is not kept. Only the first read
 * counts, or a tab in the background would take the place of the one opened last.
 */
export function keepProject(key: string) {
  if (key !== unread) return;
  unread = "";
  const p = byCheckout(key);
  store(browser, LAST_KEY, p ? written(p) : key);
}

/** The project the tab, else any tab, last had. */
const had = parsed(stored(tab, TAB_KEY) || stored(browser, LAST_KEY));
if (typeof had === "string") old = had;
else {
  named.value = new Map([[had.checkout, had]]);
  project.value = unread = had.checkout;
}

// before any page draws
route.subscribe(() => void settle());

export const bound = signal(stored(tab, BOUND_KEY) !== "");

/** bind marks the tab as one that `f10 web` opened. */
export function bind(on = true) {
  bound.value = on;
  store(tab, BOUND_KEY, on ? "1" : "");
}

/** listedAs is the listed project a checkout belongs to. */
export function listedAs(root: string): KnownProject | undefined {
  const key = projectAt(root)?.checkout;
  return key ? projects.value.find((p) => p.checkout === key) : undefined;
}

/**
 * ours says whether this tab shows what belongs to root. Something of no
 * listed project shows in every tab, because an ask nobody sees leaves its
 * agent waiting.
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
 * main checkout, because two projects of one name may each have a task of that id.
 */
const titles = signal(new Map<string, string>());

const titleKey = (proj: string, id: string) => `${keyOf(proj)}|${id.toUpperCase()}`;

/** moveTitles gives main the titles and the addresses read under a worktree's path before the daemon said whose it is. */
function moveTitles(path: string, main: string) {
  const at = `${mainOf(path)}|`;
  for (const map of [titles, addresses]) {
    if (![...map.peek().keys()].some((k) => k.startsWith(at))) continue;
    map.value = new Map([...map.peek()].map(([k, v]) => [k.startsWith(at) ? `${main}|${k.slice(at.length)}` : k, v]));
  }
}

/** Whose task each address is, and what the addresses of a project's issues open with and its ids too. */
const addresses = signal(new Map<string, string>());

/** The requests read so far, by address. */
const requests = signal(new Map<string, PrLike>());

/** linksKnown changes with anything a text's links are drawn from. */
export const linksKnown = computed(() => ({ titles: titles.value, addresses: addresses.value, requests: requests.value, names: [projects.value, named.value, mains.value] }));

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
  if (!sameProject(o.project, proj)) return "";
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

/** openKey is which agents are open and which of them wait in their own pane: what a task's move and its keys are read from. */
const openKey = (list: Agent[]) =>
  list
    .map((a) => `${a.workspaceId} ${a.paneId} ${a.status === AgentStatus.WAITING}`)
    .sort()
    .join("\n");

/** refreshAgents reads the agents. One that opened, closed, or began or stopped waiting in its pane moves its task on the saved board, and no event tells of every one. */
export async function refreshAgents() {
  if (!can(caller.value, P.listAgents) || !can(caller.value, P.listWorkspaces)) return;
  try {
    const [a, w] = await Promise.all([api.agents.listAgents({}), api.agents.listWorkspaces({})]);
    if (agents.value !== null && openKey(agents.value) !== openKey(a.agents)) later("board");
    agents.value = a.agents;
    workspaces.value = w.workspaces;
    agentsError.value = "";
  } catch (e) {
    agentsError.value = message(e);
  }
}

/** renameNamed reads the names of the projects the list does not have again: a second project of one name changes the first one's too. */
async function renameNamed(list: KnownProject[]) {
  if (!can(caller.peek(), P.resolve)) return;
  const rest = [...named.peek().values()].filter((p) => !list.some((x) => x.checkout === p.checkout));
  const read = await Promise.all(rest.map((p) => api.projects.resolveProject({ project: p.checkout }).then((r) => r.project ?? p, () => p)));
  // one that was named meanwhile stays
  named.value = new Map([...[...named.peek().values()].filter((p) => !list.some((x) => x.checkout === p.checkout)), ...read.filter((p) => named.peek().has(p.checkout))].map((p) => [p.checkout, p]));
}

/** refreshProjects reads the list of projects, and with it the names an address uses. */
export async function refreshProjects() {
  if (!can(caller.value, P.projects)) {
    projectsRead.value = "failed";
    return;
  }
  try {
    const list = (await api.projects.listProjects({})).projects;
    // a path that could not be asked about is asked about again
    mains.value = new Map([...mains.peek()].filter(([path]) => asked.has(path)));
    projects.value = list;
    projectsRead.value = "ok";
    openFirst();
    await renameNamed(list);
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

/** settingsChanged counts what can make a page of settings old: a settings file that changed, a wake, and a stream that came back. */
export const settingsChanged = signal(0);

/** The kinds that count for boardChanged. */
const BOARD_KINDS = new Set([
  "request_changed",
  "task_status_changed",
  "batch_step",
  "watch_reported",
  "task_signoff",
  "task_size_set",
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
  else if (key === "settings") settingsChanged.value++;
  else void refreshRuns();
});

/** inboxOf is the inbox that lists an ask of root. */
export function inboxOf(root: string): string {
  const own = ours(root) ? undefined : listedAs(root);
  return (own ? hrefTo(own.checkout, { page: "inbox" }) : hrefTo(project.value, { page: "inbox" })) ?? "/inbox";
}

/** tell notifies of an ask, once the names are read again: the tab it is for may have a newer one than this tab knows. */
async function tell(ask: Ask) {
  await refreshProjects();
  const where = askProject(ask);
  // a tab opened for one project says nothing of another's ask, which its inbox does not list
  if (!bound.value || ours(where)) void notifyAsk(ask, inboxOf(where), taskTitle(where, ask.labels.task ?? ""));
}

/** movesDialog says an agent stopped on a dialog in its pane, or went on from one. Every turn's end is a wait too, and is none. */
const movesDialog = ({ payload: p }: Event) =>
  (p.case === "waitStarted" || p.case === "waitEnded") && ["permission", "question"].includes(p.value.reason);

/** onEvent refetches what an event changed, rather than folding it in. */
export function onEvent(e: Event) {
  if (e.kind.startsWith("ask_")) {
    later("asks");
    if (e.payload.case === "askRaised" && e.payload.value.ask) void tell(e.payload.value.ask);
  }
  // a finish takes a task off Now, and a hidden or returned candidate changes
  // the pool beside it. A status the tracker changed counts for the board,
  // which the same pages follow
  if (e.kind.startsWith("now_") || e.kind === "task_finished" || e.kind === "candidate_marked") later("day");
  if (BOARD_KINDS.has(e.kind) || movesDialog(e)) later("board");
  if (e.kind === "service_changed") later("servers");
  if (e.kind === "explain_changed") later("explains");
  if (e.kind === "settings_changed") later("settings");
  later("runs");
  // an agent's runs and asks move with these events, but its idle or
  // working status raises none, so the Agents screen also polls
  later("agents");
}

function reload() {
  void refreshProjects();
  void refreshRuns();
  void refreshAsks();
  void refreshAgents();
}

/** start loads every list and follows the event stream until stop. */
export function start(): () => void {
  const ctl = new AbortController();
  void settle(true);
  reload();
  if (can(caller.value, P.events)) {
    let lost = false;
    void runLive(
      {
        watch: (after, tail, signal) => api.events.watchEvents({ after, tail }, { signal }),
        onEvent,
        onState: (s) => {
          // a daemon that was away recorded no edit
          if (s === "live" && lost) later("settings");
          lost = s === "down" || (lost && s !== "live");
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
    later("settings");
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
    // a run that timed out, an ask that was dropped or an agent that waits may write no event
    if (document.visibilityState !== "visible") return;
    void refreshAsks();
    void refreshRuns(true);
    void refreshAgents();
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
