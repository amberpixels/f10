import type { Panel } from "./shell/panels";

/** The project's pages that are one word in an address. */
const SECTIONS = ["now", "inbox", "agents", "candidates", "changes", "servers", "settings"] as const;
export type Section = (typeof SECTIONS)[number];
/** The lists of records. */
export type List = "explains" | "audits";

/** A Place is what an address shows. How it is shown, such as a search, stays in the query. */
export type Place =
  /** section is a part of Settings. */
  | { page: Section | List; section?: string }
  | { page: "finished"; date?: string }
  | { page: "explain" | "audit"; name: string }
  /** An explain that has no record yet, by its run. */
  | { page: "run"; run: string }
  | { page: "task" | "demo"; task: string }
  | { page: "file"; task: string; kind: string; name: string }
  | { page: "pick"; id: string }
  /** The landing page, whichever that is for the token. */
  | { page: "home" }
  /** A panel over Now, which only old addresses name. */
  | { page: "panel"; panel: Panel };

/** What an address says: the place, and the project by its name, or by the id or path an old address holds. */
export type Address = { name: string; ref: string; place: Place; q: URLSearchParams };

const isSection = (s: string): s is Section => (SECTIONS as readonly string[]).includes(s);

/**
 * OLD is the addresses from before one named its project, each with the keys
 * its place takes from the query. A saved link holds them, and `f10 web` of
 * an older release still opens some. No project may have one of these words as
 * its name, which the daemon sees to.
 */
export const OLD: Record<string, [keys: string[], place: (...values: string[]) => Place]> = {
  ...Object.fromEntries(SECTIONS.map((page) => [page, [[], () => ({ page })]])),
  project: [[], () => ({ page: "candidates" })],
  board: [[], () => ({ page: "changes" })],
  // Now was Today at /day, and with a date a past one
  day: [["d"], (date) => (date ? { page: "finished", date } : { page: "now" })],
  finished: [["d"], (date) => ({ page: "finished", ...(date && { date }) })],
  explains: [[], () => ({ page: "explains" })],
  audits: [[], () => ({ page: "audits" })],
  explain: [["n", "run"], (name, run) => (name ? { page: "explain", name } : run ? { page: "run", run } : { page: "explains" })],
  audit: [["n"], (name) => (name ? { page: "audit", name } : { page: "audits" })],
  task: [["t"], (task) => (task ? { page: "task", task } : { page: "home" })],
  demo: [["t"], (task) => (task ? { page: "demo", task } : { page: "home" })],
  artifact: [["t", "k", "n"], (task, kind, name) => (task ? { page: "file", task, kind, name } : { page: "home" })],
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
  if (first === "now" && second === "finished") return { page: "finished", ...(third && { date: third }) };
  if (first === "settings" && second) return { page: first, section: second };
  if (isSection(first)) return { page: first };
  if (first === "records") {
    if (second === "explains" && third === "run" && more.length) return { page: "run", run: more.join("/") };
    if (second === "audits") return third ? { page: "audit", name: rest(2) } : { page: "audits" };
    return second === "explains" && third ? { page: "explain", name: rest(2) } : { page: "explains" };
  }
  if (first === "tasks" && second) {
    if (third === "demo") return { page: "demo", task: second };
    if (third === "files" && more.length > 1) return { page: "file", task: second, kind: more[0], name: rest(4) };
    return { page: "task", task: second };
  }
  return { page: "home" };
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
  const old = parts.length === 1 && Object.hasOwn(OLD, parts[0]) ? OLD[parts[0]] : undefined;
  if (old) return { name: "", ref: p || root, place: old[1](...old[0].map(take)), q };
  if (!parts.length) return { name: "", ref: p || root, place: { page: "home" }, q };
  return { name: parts[0].toLowerCase(), ref: "", place: under(parts.slice(1)), q };
}

/** The path of a place, after the project's name. */
function pathOf(place: Place): string[] {
  switch (place.page) {
    case "finished":
      return ["now", "finished", ...(place.date ? [place.date] : [])];
    case "explains":
    case "audits":
      return ["records", place.page];
    case "explain":
      return ["records", "explains", ...place.name.split("/")];
    case "audit":
      return ["records", "audits", ...place.name.split("/")];
    case "run":
      return ["records", "explains", "run", place.run];
    case "task":
      return ["tasks", place.task];
    case "demo":
      return ["tasks", place.task, "demo"];
    case "file":
      return ["tasks", place.task, "files", place.kind, ...place.name.split("/")];
    case "panel":
      return [place.panel === "new" ? "capture" : "start"];
    case "pick":
    case "home":
      return [];
    default:
      return [place.page, ...(place.section ? [place.section] : [])];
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
  else if (place.page !== "home" && !isSection(place.page)) return undefined;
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
