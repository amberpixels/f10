
import type { NowChange } from "../now/read";

/** One change to Now, as the built-in page makes it. */
export type TemplateCall =
  | { kind: "edit"; task: string; change: NowChange }
  | { kind: "putOff"; task: string; reason: string };

/**
 * The changes a template may ask for: Now's own, each one recorded
 * change a person can change back, so none asks for a confirmation. No
 * other action is here, and one is added only on purpose. A time to land in
 * needs a date, which Now has none of, so there is no window.
 */
const SHARED = ["reorder", "group", "note", "after", "add", "remove"];

/** What each version of the data calls putting a task off. Version 1 is the Day's, where a task moved to another date. */
const PUT_OFF: Record<number, string> = { 1: "move", 2: "putOff" };

/** actionsOf is every action a template of a version may ask for. */
export const actionsOf = (version: number): string[] => [...SHARED, PUT_OFF[version]];

const text = (v: unknown): string | null => (typeof v === "string" ? v.trim() : null);
const id = (v: unknown): string | null => text(v) || null;
const optional = (v: unknown): string | null => (v === undefined || v === null ? "" : text(v));
const ids = (v: unknown): string[] | null =>
  Array.isArray(v) && v.every((x) => typeof x === "string" && x.trim() !== "") ? v.map((x: string) => x.trim()) : null;

/**
 * templateCall reads what a template sent as a change to Now. It returns why
 * not as a string: a name outside the table, or arguments of another shape.
 * It takes no project, which the built-in page fixes itself.
 */
export function templateCall(version: number, name: string, args: unknown): TemplateCall | string {
  if (!actionsOf(version).includes(name)) return `"${name}" is not an action a template can take`;
  const a = (args && typeof args === "object" ? args : {}) as Record<string, unknown>;
  const bad = `"${name}" was sent arguments of another shape`;
  const task = id(a.task);
  const edit = (change: NowChange, on = task): TemplateCall | string => (on === null ? bad : { kind: "edit", task: on, change });

  switch (name) {
    case "reorder": {
      const tasks = ids(a.tasks);
      return tasks && tasks.length > 0 ? edit({ case: "order", value: { tasks } }, "") : bad;
    }
    case "group": {
      const group = id(a.group);
      return group ? edit({ case: "group", value: group }) : bad;
    }
    case "note": {
      const note = text(a.note);
      return note === null ? bad : edit({ case: "note", value: note });
    }
    case "after": {
      const tasks = ids(a.after);
      return tasks ? edit({ case: "after", value: { tasks } }) : bad;
    }
    case "add":
      return task ? edit({ case: "added", value: { task } }) : bad;
    case "remove": {
      const reason = optional(a.reason);
      return reason === null ? bad : edit({ case: "removed", value: reason });
    }
    default: {
      const reason = optional(a.reason);
      // a template that still names a time is told, and nothing is dropped in silence
      if (optional(a.notBefore) !== "" || optional(a.landBy) !== "") return `"${name}" takes no time: a task put off has no date to land on`;
      return task === null || reason === null ? bad : { kind: "putOff", task, reason };
    }
  }
}
