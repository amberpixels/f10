import { P } from "../api";
import type { IconName } from "../kit/Icon";
import { type List, type Place, readLink, type Section, taskOf, writeAddress } from "../places";
import { onOrigin } from "../router";
import { caller, can } from "../session";
import { address, hasServers, hrefTo, project } from "../store";

/** A Row is a page's place in the sidebar. Artifacts is one, by its first list. */
export type Row = { page: Section | "explains"; label: string; icon: IconName };

/** The sidebar's pages: the two the work is done on, those that serve it, and the foot. A page the token cannot use is left out. */
export function rows(): { main: Row[]; more: Row[]; foot: Row[] } {
  const c = caller.value;
  const shown = (all: (Row & { show: boolean })[]) => all.filter((r) => r.show);
  return {
    main: shown([
      { page: "home", label: "Home", icon: "home", show: can(c, P.now) },
      { page: "tasks", label: "Tasks", icon: "tasks", show: can(c, P.candidates) },
    ]),
    more: shown([
      { page: "explains", label: "Artifacts", icon: "file", show: can(c, P.listRecords) && can(c, P.getRecord) },
      { page: "agents", label: "Agents", icon: "agent", show: can(c, P.listAgents) && can(c, P.listWorkspaces) },
      // only for a project with services
      { page: "apps", label: "Apps", icon: "app", show: can(c, P.listServices) && hasServers() },
    ]),
    foot: shown([{ page: "settings", label: "Settings", icon: "settings", show: can(c, P.settings) }]),
  };
}

/** landing is the page an address with no page shows: Home, or the first page the token can use, one with no row included. */
export function landing(): { page: Section | List } {
  const { main, more, foot } = rows();
  const first = [...main, ...more, ...foot][0]?.page;
  return { page: first ?? (!can(caller.value, P.listAsks) && can(caller.value, P.board) ? "changes" : "notifications") };
}

/** placeNow is the page that is up. A panel stands over the landing page. */
export function placeNow(): Exclude<Place, { page: "landing" | "panel" }> {
  const { place } = address.value;
  return place.page === "landing" || place.page === "panel" ? landing() : place;
}

/** listOf is the list a record is in. */
export const listOf = (p: Place): List | undefined => {
  if (p.page === "explain" || p.page === "run" || p.page === "explains") return "explains";
  return p.page === "audit" || p.page === "audits" ? "audits" : undefined;
};

/**
 * rowOf is the row a page lights: the section its address is in. A task's
 * pages and a pick are in none, because they are reached from many, and one
 * address must look the same whichever way the person came. Notifications and
 * Changes have no row.
 */
export function rowOf(p: Place): Row["page"] | "" {
  if (listOf(p)) return "explains";
  if (p.page === "finished") return "tasks";
  return p.page === "home" || p.page === "tasks" || p.page === "agents" || p.page === "apps" || p.page === "settings" ? p.page : "";
}

/** pageHref is a page of the project that is open. */
export function pageHref(page: Section | List): string {
  return hrefTo(project.value, { page }) ?? "/";
}

/** switchPlace is what another project opens on: the page that is up. A record goes to its list, and a task, a file or what was finished to the landing page. */
export function switchPlace(): Place {
  const { place } = address.value;
  // such an address stays up only while no project is known, and its panel opens once one is
  if (place.page === "panel") return place;
  const now = placeNow();
  const list = listOf(now);
  if (list) return { page: list };
  return now.page === "finished" || now.page === "pick" || taskOf(now) ? landing() : now;
}

// between the pages of one task the first way in stays, or its demo would lead back to the demo
onOrigin((here, to, was) => {
  const [a, b] = [readLink(here), readLink(to)];
  return taskOf(a.place) && a.name === b.name && taskOf(a.place).toLowerCase() === taskOf(b.place).toLowerCase() ? was : here;
});

/**
 * wayBack is the link at the top of a task's page. It leads to the page the
 * person came from, as it was. A task opened directly leads to the landing page.
 */
export function wayBack(from: string): { href: string; label: string } {
  const at = from ? readLink(from) : undefined;
  const known = at && (at.place.page === "landing" || at.place.page === "panel" ? undefined : at.place);
  const place = known ?? landing();
  const to = known ? from : (hrefTo(project.value, place) ?? writeAddress("", place) ?? "/");
  const label = taskOf(place) || (place.page === "pick" ? "the standup's pick" : place.page === "finished" ? "What was finished" : TITLES[listOf(place) ?? place.page]);
  return { href: to, label: `Back to ${label}` };
}

const TITLES: Record<string, string> = {
  home: "Home", tasks: "Tasks", explains: "Artifacts", audits: "Artifacts", agents: "Agents", apps: "Apps", settings: "Settings", notifications: "Notifications", changes: "Changes",
};
