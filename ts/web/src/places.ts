import type { Panel } from "./shell/panels";

/** The project's pages that are one word in an address. */
const SECTIONS = ["home", "tasks", "artifacts", "agents", "apps", "notifications", "changes", "settings"] as const;
export type Section = (typeof SECTIONS)[number];
const FILTERS = ["demos", "plans", "reviews", "explains", "audits", "other"] as const;
/** What Artifacts can be narrowed to. */
export type Filter = (typeof FILTERS)[number];

/** A Place is what an address shows. How it is shown, such as a search, stays in the query. */
export type Place =
  /** section is a part of Settings, and filter of Artifacts. */
  | { page: Section; section?: string; filter?: Filter }
  | { page: "finished"; date?: string }
  | { page: "explain" | "audit"; name: string }
  /** An explain that has no record yet, by its run. */
  | { page: "run"; run: string }
  | { page: "task" | "demo"; task: string }
  | { page: "file"; task: string; kind: string; name: string }
  | { page: "pick"; id: string }
  /** No page is named: the landing page, whichever that is for the token. */
  | { page: "landing" }
  /** A panel over the landing page, which only old addresses name. */
  | { page: "panel"; panel: Panel };

/** What an address says: the place, and the project by its name, or by the id or path an old address holds. */
export type Address = { name: string; ref: string; place: Place; q: URLSearchParams };

const isFilter = (s: string): s is Filter => (FILTERS as readonly string[]).includes(s);
const isSection = (s: string): s is Section => (SECTIONS as readonly string[]).includes(s);

/** What the sections were called before. Saved links hold these words, with a project in front and without. */
const WAS: Record<string, Section> = { now: "home", candidates: "tasks", servers: "apps", inbox: "notifications" };

/**
 * BARE is the addresses of one word: a section's where the token gets no
 * project's name, and those from before an address named its project. Each has
 * the keys its place takes from the query. A saved link holds them, and `f10
 * web` of an older release still opens some. The daemon gives no project one
 * of these words as its name.
 */
export const BARE: Record<string, [keys: string[], place: (...values: string[]) => Place]> = {
  ...Object.fromEntries(SECTIONS.map((page) => [page, [[], () => ({ page })]])),
  ...Object.fromEntries(Object.entries(WAS).map(([word, page]) => [word, [[], () => ({ page })]])),
  project: [[], () => ({ page: "tasks" })],
  board: [[], () => ({ page: "changes" })],
  // Home was Today at /day, and with a date a past one
  day: [["d"], (date) => (date ? { page: "finished", date } : { page: "home" })],
  finished: [["d"], (date) => ({ page: "finished", ...(date && { date }) })],
  explains: [[], () => ({ page: "artifacts", filter: "explains" })],
  audits: [[], () => ({ page: "artifacts", filter: "audits" })],
  explain: [["n", "run"], (name, run) => (name ? { page: "explain", name } : run ? { page: "run", run } : { page: "artifacts", filter: "explains" })],
  audit: [["n"], (name) => (name ? { page: "audit", name } : { page: "artifacts", filter: "audits" })],
  task: [["t"], (task) => (task ? { page: "task", task } : { page: "landing" })],
  demo: [["t"], (task) => (task ? { page: "demo", task } : { page: "landing" })],
  artifact: [["t", "k", "n"], (task, kind, name) => (task ? { page: "file", task, kind, name } : { page: "landing" })],
  capture: [[], () => ({ page: "panel", panel: "new" })],
  start: [[], () => ({ page: "panel", panel: "start" })],
};

function decode(part: string): string {
  try {
    return decodeURIComponent(part);
  } catch {
    // a stray % typed by hand
    return part;
  }
}

/** The place under a project's name, by the parts after it. A file's or a record's name may hold slashes, so it takes the rest. */
function under(parts: string[]): Place {
  const [first = "", second = "", third = "", ...more] = parts;
  const rest = (n: number) => parts.slice(n).join("/");
  // no tracker gives a task this id
  if ((first === "tasks" || first === "now") && second === "finished") return { page: "finished", ...(third && { date: third }) };
  if (first === "settings" && second) return { page: first, section: second };
  if (first === "artifacts" || first === "records") {
    if (second === "explains" && third === "run" && more.length) return { page: "run", run: more.join("/") };
    if (second === "audits" && third) return { page: "audit", name: rest(2) };
    if (second === "explains" && third) return { page: "explain", name: rest(2) };
    return { page: "artifacts", ...(isFilter(second) && { filter: second }) };
  }
  if (first === "tasks" && second) {
    if (third === "demo") return { page: "demo", task: second };
    if (third === "files" && more.length > 1) return { page: "file", task: second, kind: more[0], name: rest(4) };
    return { page: "task", task: second };
  }
  if (isSection(first)) return { page: first };
  if (Object.hasOwn(WAS, first)) return { page: WAS[first] };
  return { page: "landing" };
}

/** readAddress is what an address says, an old one included. */
export function readAddress(path: string, query: URLSearchParams): Address {
  const parts = path.split("/").filter(Boolean).map(decode);
  const q = new URLSearchParams(query);
  const take = (key: string) => {
    const value = q.get(key) ?? "";
    q.delete(key);
    return value;
  };
  if (parts[0] === "pick") return { name: "", ref: "", place: { page: "pick", id: parts[1] ?? take("id") }, q };
  // a link made before the pages shared one name for the project says root
  const [p, root] = [take("p"), take("root")];
  const old = parts.length === 1 && Object.hasOwn(BARE, parts[0]) ? BARE[parts[0]] : undefined;
  if (old) return { name: "", ref: p || root, place: old[1](...old[0].map(take)), q };
  if (!parts.length) return { name: "", ref: p || root, place: { page: "landing" }, q };
  return { name: parts[0].toLowerCase(), ref: "", place: under(parts.slice(1)), q };
}

/** The path of a place, after the project's name. */
function pathOf(place: Place): string[] {
  switch (place.page) {
    case "finished":
      return ["tasks", "finished", ...(place.date ? [place.date] : [])];
    case "explain":
      return ["artifacts", "explains", ...place.name.split("/")];
    case "audit":
      return ["artifacts", "audits", ...place.name.split("/")];
    case "run":
      return ["artifacts", "explains", "run", place.run];
    case "task":
      return ["tasks", place.task];
    case "demo":
      return ["tasks", place.task, "demo"];
    case "file":
      return ["tasks", place.task, "files", place.kind, ...place.name.split("/")];
    case "panel":
      return [place.panel === "new" ? "capture" : "start"];
    case "pick":
    case "landing":
      return [];
    default:
      return [place.page, place.section ?? place.filter ?? ""].filter(Boolean);
  }
}

/** How a place is shown. An empty value is left out. */
export type How = Record<string, string | undefined> | URLSearchParams;

/**
 * writeAddress is the address of a place in the project of that name. With no
 * name it is one only for a section and a pick: the tab then says which
 * project it is, and every other place would be of no project.
 */
export function writeAddress(name: string, place: Place, how: How = {}): string | undefined {
  let parts = pathOf(place);
  if (place.page === "pick") parts = ["pick", place.id].filter(Boolean);
  else if (place.page === "panel") parts = pathOf(place);
  else if (name) parts = [name, ...parts];
  else if (place.page !== "landing" && !isSection(place.page)) return undefined;
  const q = new URLSearchParams();
  // a panel has no address of its own, only the old one
  if (place.page === "panel" && name) q.set("p", name);
  for (const [k, v] of how instanceof URLSearchParams ? how : Object.entries(how)) if (v) q.set(k, v);
  const query = q.toString();
  return `/${parts.map(encodeURIComponent).join("/")}${query && `?${query}`}`;
}

/** taskOf is the task a page is about, "" for any other page. */
export const taskOf = (p: Place) => ("task" in p ? p.task : "");

/** isDocument says a place is one to read. It opens over the page. A demo is not, because its report is a page of screenshots. */
export const isDocument = (p: Place) => p.page === "file" || p.page === "explain" || p.page === "run" || p.page === "audit";

/** isOver says a place can be shown over a page: a document, or a task in its short version. */
export const isOver = (p: Place) => isDocument(p) || p.page === "task";

/** samePlace says two addresses are of one place, however each is shown. An id is the same in any case. */
export const samePlace = (a: Address, b: Address) =>
  a.name === b.name && writeAddress("-", a.place)?.toLowerCase() === writeAddress("-", b.place)?.toLowerCase();

/** readLink is what a link's address says. */
export function readLink(to: string): Address {
  const url = new URL(to, "http://x");
  return readAddress(url.pathname, url.searchParams);
}
