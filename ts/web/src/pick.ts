import type { Pick, PickProject } from "../../gen/f10/v1/day_pb";

/** The line of a report its Next section replaces, as the daemon checks it. */
export const NEXT_MARKER = "<!-- next -->";

/** tickKey names one task of a pick: two projects may share an id. */
export const tickKey = (project: string, id: string) => `${project}\n${id.toUpperCase()}`;

/** initialTicks is the ticks a pick opens with: the fixed ones and the ones today's Day already holds. */
export function initialTicks(pick: Pick): Set<string> {
  const out = new Set<string>();
  for (const p of pick.projects) {
    for (const t of p.tasks) if (t.ticked || t.fixed) out.add(tickKey(p.name, t.task?.id ?? ""));
  }
  return out;
}

/** picked is the ticks per project in the offer's order, a fixed task always among them. */
export function picked(pick: Pick, ticks: Set<string>): PickProject[] {
  return pick.projects
    .map((p) => ({ ...p, tasks: p.tasks.filter((t) => t.fixed || ticks.has(tickKey(p.name, t.task?.id ?? ""))) }))
    .filter((p) => p.tasks.length > 0);
}

/** choices is the ticks as the answer carries them. */
export function choices(pick: Pick, ticks: Set<string>): Choice[] {
  return picked(pick, ticks).map((p) => ({ project: p.name, tasks: p.tasks.map((t) => t.task?.id ?? "") }));
}

/** A Choice is the tasks ticked in one project. */
export type Choice = { project: string; tasks: string[] };

/**
 * composeNext is the Next section's lines: each ticked task's own line, as
 * the standup wrote it, under its project's heading when the pick has
 * several projects.
 */
export function composeNext(pick: Pick, ticks: Set<string>): string {
  const several = pick.projects.length > 1;
  const lines: string[] = [];
  for (const p of picked(pick, ticks)) {
    if (several && p.heading) lines.push(p.heading);
    for (const t of p.tasks) if (t.line) lines.push(t.line);
  }
  return lines.join("\n");
}

/** composeReport is the report with its Next section filled from the ticks. */
export function composeReport(pick: Pick, ticks: Set<string>): string {
  // a function, because a replacement string reads "$&" and "$'" in a task's line as patterns
  return pick.report.replace(NEXT_MARKER, () => composeNext(pick, ticks));
}

/** sameTicks reports two sets of ticks as one choice. */
export function sameTicks(a: Set<string>, b: Set<string>): boolean {
  return a.size === b.size && [...a].every((k) => b.has(k));
}
