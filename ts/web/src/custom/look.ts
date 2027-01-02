import { signal } from "@preact/signals";

import type { Dashboard } from "../../../gen/f10/v1/projects_pb";
import { P } from "../api";
import { caller, can } from "../session";
import { api, sameProject } from "../store";

/** How a project wants f10 web drawn, as last read, with the project it is of. */
export const dashboard = signal<{ project: string; value: Dashboard } | null>(null);

let asked = 0;

/**
 * loadDashboard reads project's look. A read that fails, or a caller
 * who may not read it, leaves the built-in look.
 */
export async function loadDashboard(project: string): Promise<void> {
  const mine = ++asked;
  if (!project.trim() || !can(caller.value, P.dashboard)) {
    dashboard.value = null;
    return;
  }
  // another project's look is dropped at once, and the same project's stays until the new read
  if (dashboard.value && !sameProject(dashboard.value.project, project)) dashboard.value = null;
  try {
    const res = await api.projects.getDashboard({ project });
    if (mine === asked) dashboard.value = res.dashboard ? { project, value: res.dashboard } : null;
  } catch {
    if (mine === asked) dashboard.value = null;
  }
}

/** dashboardOf is the look read for project, undefined when none is. */
export function dashboardOf(project: string): Dashboard | undefined {
  const d = dashboard.value;
  return d && sameProject(d.project, project) ? d.value : undefined;
}

/**
 * blocksOf is the blocks a page shows, in order. It is the project's list
 * where one is declared, else builtin. A block this client does not know,
 * which a newer daemon may name, is skipped.
 */
export function blocksOf(project: string, page: string, builtin: readonly string[], known: readonly string[]): string[] {
  const declared = dashboardOf(project)?.pages.find((p) => p.name === page)?.blocks;
  if (!declared || declared.length === 0) return [...builtin];
  return declared.filter((b) => known.includes(b));
}

/** layoutOf is the blocks a project's own layout names for a page, undefined where it has none. */
export function layoutOf(project: string, page: string): string[] | undefined {
  const p = dashboardOf(project)?.pages.find((p) => p.name === page);
  return p?.declared ? p.blocks : undefined;
}

/** templateOf is the HTML file that replaces a page, "" for the built-in page. */
export function templateOf(project: string, page: string): string {
  return dashboardOf(project)?.pages.find((p) => p.name === page)?.template ?? "";
}

/** A web file as the daemon served it. */
export type ReadFile = (name: string) => Promise<{ type: string; bytes: Uint8Array }>;

/** fileReader reads project's web files through the API, with the caller's token. */
export function fileReader(project: string): ReadFile {
  return async (name) => {
    const res = await api.projects.getDashboardFile({ project, name });
    return { type: res.contentType, bytes: res.content };
  };
}
