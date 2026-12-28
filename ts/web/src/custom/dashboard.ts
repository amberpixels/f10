import { signal } from "@preact/signals";
import { useEffect } from "preact/hooks";

import type { Dashboard } from "../../../gen/f10/v1/projects_pb";
import { P } from "../api";
import { projectLabel } from "../format";
import { caller, can } from "../session";
import { api } from "../store";

/** How a project wants its dashboard drawn, as last read, with the project it is of. */
export const dashboard = signal<{ project: string; value: Dashboard } | null>(null);

/**
 * The project the open page shows, which the page sets once it has settled
 * on one: the address may name none, and a pick is stored only after its
 * board loads. The theme follows it, so a page and its look never differ.
 */
export const shownProject = signal("");

/** useShownProject tells the theme which project this page shows, for as long as the page is open. */
export function useShownProject(project: string) {
  useEffect(() => {
    shownProject.value = project;
    return () => {
      shownProject.value = "";
    };
  }, [project]);
}

let asked = 0;

/**
 * loadDashboard reads project's dashboard. A read that fails, or a caller
 * who may not read it, leaves the built-in look.
 */
export async function loadDashboard(project: string): Promise<void> {
  const mine = ++asked;
  if (!project.trim() || !can(caller.value, P.dashboard)) {
    dashboard.value = null;
    return;
  }
  // another project's look is dropped at once; the same project's stays until the new read
  if (dashboard.value && projectLabel(dashboard.value.project) !== projectLabel(project)) dashboard.value = null;
  try {
    const res = await api.projects.getDashboard({ project });
    if (mine === asked) dashboard.value = res.dashboard ? { project, value: res.dashboard } : null;
  } catch {
    if (mine === asked) dashboard.value = null;
  }
}

/** dashboardOf is the dashboard read for project, undefined when none is. */
export function dashboardOf(project: string): Dashboard | undefined {
  const d = dashboard.value;
  return d && projectLabel(d.project) === projectLabel(project) ? d.value : undefined;
}

/**
 * blocksOf is the blocks a page shows, in order: the project's list, kept to
 * the blocks this client draws, else builtin. A block this client does not
 * know, which a newer daemon may name, is skipped.
 */
export function blocksOf(project: string, page: string, builtin: readonly string[], known: readonly string[]): string[] {
  const declared = dashboardOf(project)?.pages.find((p) => p.name === page)?.blocks;
  if (!declared || declared.length === 0) return [...builtin];
  return declared.filter((b) => known.includes(b));
}

/** templateOf is the HTML file that replaces a page, "" for the built-in page. */
export function templateOf(project: string, page: string): string {
  return dashboardOf(project)?.pages.find((p) => p.name === page)?.template ?? "";
}

/** A dashboard file as the daemon served it. */
export type ReadFile = (name: string) => Promise<{ type: string; bytes: Uint8Array }>;

/** fileReader reads project's dashboard files through the API, with the caller's token. */
export function fileReader(project: string): ReadFile {
  return async (name) => {
    const res = await api.projects.getDashboardFile({ project, name });
    return { type: res.contentType, bytes: res.content };
  };
}
