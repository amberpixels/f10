import { P } from "../api";
import { type List, type Place, readAddress, type Section, taskOf, writeAddress } from "../places";
import { onOrigin } from "../router";
import { caller, can } from "../session";
import { address, hasServers, hrefTo, project } from "../store";

/** A Tab is a section of the band. Records is one, by its first list. */
export type Tab = { page: Section | "explains"; label: string };

/** The band's pages, most used first. A page the token cannot use is left out. */
export function tabs(): Tab[] {
  const c = caller.value;
  const all: (Tab & { show: boolean })[] = [
    { page: "now", label: "Now", show: can(c, P.now) },
    { page: "inbox", label: "Inbox", show: can(c, P.listAsks) },
    { page: "agents", label: "Agents", show: can(c, P.listAgents) && can(c, P.listWorkspaces) },
    { page: "candidates", label: "Candidates", show: can(c, P.candidates) },
    { page: "changes", label: "Changes", show: can(c, P.board) },
    { page: "explains", label: "Records", show: can(c, P.listRecords) && can(c, P.getRecord) },
    // only for a project with services, so every other project's tabs are as they were
    { page: "servers", label: "Servers", show: can(c, P.listServices) && hasServers() },
    { page: "settings", label: "Settings", show: can(c, P.settings) },
  ];
  return all.filter((t) => t.show);
}

/** landing is the page an address with no page shows: Now, or the first page the token can use. */
export function landing(): { page: Section | List } {
  return { page: tabs()[0]?.page ?? "inbox" };
}

/** placeNow is the page that is up. A panel stands over the landing page. */
export function placeNow(): Exclude<Place, { page: "home" | "panel" }> {
  const { place } = address.value;
  return place.page === "home" || place.page === "panel" ? landing() : place;
}

/** listOf is the list a record is in. */
export const listOf = (p: Place): List | undefined => {
  if (p.page === "explain" || p.page === "run" || p.page === "explains") return "explains";
  return p.page === "audit" || p.page === "audits" ? "audits" : undefined;
};

/**
 * tabOf is the tab a page lights: the section its address is in. A task's
 * pages and a pick are in none, because they are reached from many, and one
 * address must look the same whichever way the person came.
 */
export function tabOf(p: Place): Tab["page"] | "" {
  if (listOf(p)) return "explains";
  if (p.page === "finished") return "now";
  return taskOf(p) || p.page === "pick" ? "" : (p as { page: Tab["page"] }).page;
}

/** pageHref is a page of the tab's project. */
export function pageHref(page: Section | List): string {
  return hrefTo(project.value, { page }) ?? "/";
}

/** switchPlace is what another project opens on: the page that is up. A record goes to its list, and a task, a file or what was finished to Now. */
export function switchPlace(): Place {
  const { place } = address.value;
  // such an address stays up only while no project is known, and its panel opens once one is
  if (place.page === "panel") return place;
  const now = placeNow();
  const list = listOf(now);
  if (list) return { page: list };
  return now.page === "finished" || tabOf(now) === "" ? landing() : now;
}

const placeOf = (to: string) => {
  const url = new URL(to, location.origin);
  return readAddress(url.pathname, url.searchParams);
};

// between the pages of one task the first way in stays, or its demo would lead back to the demo
onOrigin((here, to, was) => {
  const [a, b] = [placeOf(here), placeOf(to)];
  return taskOf(a.place) && a.name === b.name && taskOf(a.place).toLowerCase() === taskOf(b.place).toLowerCase() ? was : here;
});

/**
 * wayBack is the link at the top of a task's page. It leads to the page the
 * person came from, as it was. A task opened directly leads to the landing page.
 */
export function wayBack(from: string): { href: string; label: string } {
  const at = from ? placeOf(from) : undefined;
  const known = at && (at.place.page === "home" || at.place.page === "panel" ? undefined : at.place);
  const place = known ?? landing();
  const to = known ? from : (hrefTo(project.value, place) ?? writeAddress("", place) ?? "/");
  const label = taskOf(place) || (place.page === "pick" ? "the standup's pick" : place.page === "finished" ? "What was finished" : TITLES[tabOf(place)]);
  return { href: to, label: `Back to ${label}` };
}

const TITLES: Record<string, string> = {
  now: "Now", inbox: "Inbox", agents: "Agents", candidates: "Candidates", changes: "Changes", explains: "Records", servers: "Servers", settings: "Settings",
};
