import { P } from "../api";
import { href, route } from "../router";
import { caller, can } from "../session";
import { hasServers, project } from "../store";

export type Tab = { path: string; label: string };

/** The band's pages, most used first. A page the token cannot use is left out. */
export function tabs(): Tab[] {
  const c = caller.value;
  return [
    { path: "/now", label: "Now", show: can(c, P.now) },
    { path: "/inbox", label: "Inbox", show: can(c, P.listAsks) },
    { path: "/agents", label: "Agents", show: can(c, P.listAgents) && can(c, P.listWorkspaces) },
    { path: "/candidates", label: "Candidates", show: can(c, P.candidates) },
    { path: "/board", label: "Changes", show: can(c, P.board) },
    { path: "/explains", label: "Records", show: can(c, P.listRecords) && can(c, P.getRecord) },
    // only for a project with services, so every other project's tabs are as they were
    { path: "/servers", label: "Servers", show: can(c, P.listServices) && hasServers() },
    { path: "/settings", label: "Settings", show: can(c, P.settings) },
  ].filter((t) => t.show);
}

/** landing is the page `/` shows: Now, or the first page the token can use. */
export function landing(): string {
  return tabs()[0]?.path ?? "/inbox";
}

/** The pages of a project, which a switch keeps. */
const KEPT = ["/now", "/inbox", "/agents", "/candidates", "/board", "/explains", "/audits", "/servers", "/settings"];

/** The addresses that open a panel over Now. */
export const PANEL_AT: Record<string, "new" | "start" | undefined> = { "/capture": "new", "/start": "start" };

/** What was finished, by date. It is a part of Now, and another project has other dates. */
const FINISHED = "/finished";

/** The pages of one task or one pick. Their address is left as it came: a run is found by the project it names. */
const OF_ONE = ["/task", "/demo", "/artifact", "/pick"];

/** The page of one record, and the list it is in. */
const RECORD_IN: Record<string, string | undefined> = { "/explain": "/explains", "/audit": "/audits" };

/**
 * placeOf is the page a path shows. The candidates took the home's place and
 * its address, so a saved link still opens. `/` and a path no page has, such
 * as the old Runs page's, show the landing page.
 */
export function placeOf(path: string): string {
  if (path === "/project") return "/candidates";
  return KEPT.includes(path) || path === FINISHED || OF_ONE.includes(path) || RECORD_IN[path] ? path : landing();
}

/** isOfOne says the page is about one task or one pick. */
export const isOfOne = (path: string) => OF_ONE.includes(placeOf(path));

/** tabOf is the tab a page is under: a task's own pages are under Now, and so is what was finished. Both lists of records are under one. */
export function tabOf(path: string): string {
  const place = placeOf(path);
  if (RECORD_IN[place] || place === "/audits") return "/explains";
  return isOfOne(path) || path === FINISHED ? "/now" : place;
}

/** pageHref is a page of the tab's project. */
export function pageHref(path: string): string {
  return href(path, { p: project.value });
}

/** switchHref is where another project opens: on the page that is up. A record goes to its list, and a task, a file or what was finished to Now. */
export function switchHref(to: string, from = route.value.path): string {
  // such an address stays up only while no project is known, and its panel opens once one is
  if (PANEL_AT[from]) return href(from, { p: to });
  const place = RECORD_IN[from] ?? placeOf(from);
  return href(KEPT.includes(place) ? place : landing(), { p: to });
}
