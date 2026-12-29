import type { MessageInitShape } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";

import type { DayEditedSchema } from "../../../gen/f10/v1/events_pb";

export type DayChange = MessageInitShape<typeof DayEditedSchema>["change"];

/** One change to the Day, as the built-in page makes it. */
export type DayCall =
  | { kind: "edit"; task: string; change: DayChange }
  | { kind: "move"; task: string; reason: string; from: string; before: string; to?: string };

/**
 * The changes a template may ask for: the Day's own, each one recorded
 * change a person can change back, so none asks for a confirmation. No
 * other action is here, and one is added only on purpose.
 */
export const DAY_ACTIONS = ["reorder", "group", "note", "after", "window", "add", "remove", "move"] as const;

const text = (v: unknown): string | null => (typeof v === "string" ? v.trim() : null);
const id = (v: unknown): string | null => text(v) || null;
const optional = (v: unknown): string | null => (v === undefined || v === null ? "" : text(v));
const ids = (v: unknown): string[] | null =>
  Array.isArray(v) && v.every((x) => typeof x === "string" && x.trim() !== "") ? v.map((x: string) => x.trim()) : null;
const clock = (v: unknown): string | null => {
  const s = optional(v);
  return s === null || (s !== "" && !/^([01]\d|2[0-3]):[0-5]\d$/.test(s)) ? null : s;
};
const instant = (v: unknown): Date | null | undefined => {
  if (v === undefined || v === null || v === "") return undefined;
  const d = typeof v === "string" ? new Date(v) : null;
  return d && !Number.isNaN(d.getTime()) ? d : null;
};

/**
 * dayCall reads what a template sent as a change to the Day. It returns why
 * not as a string: a name outside the table, or arguments of another shape.
 * It takes no project and no date, which the built-in page fixes itself.
 */
export function dayCall(name: string, args: unknown): DayCall | string {
  if (!(DAY_ACTIONS as readonly string[]).includes(name)) return `"${name}" is not an action a template can take`;
  const a = (args && typeof args === "object" ? args : {}) as Record<string, unknown>;
  const bad = `"${name}" was sent arguments of another shape`;
  const task = id(a.task);
  const edit = (change: DayChange, on = task): DayCall | string => (on === null ? bad : { kind: "edit", task: on, change });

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
    case "window": {
      const start = instant(a.start);
      const end = instant(a.end);
      const zone = optional(a.zone);
      if (start === null || end === null || zone === null) return bad;
      return edit({
        case: "window",
        value: { start: start && timestampFromDate(start), end: end && timestampFromDate(end), zone },
      });
    }
    case "add":
      return task ? edit({ case: "added", value: { task } }) : bad;
    case "remove": {
      const reason = optional(a.reason);
      return reason === null ? bad : edit({ case: "removed", value: reason });
    }
    default: {
      const reason = optional(a.reason);
      const from = clock(a.notBefore);
      const before = clock(a.landBy);
      return task === null || reason === null || from === null || before === null ? bad : { kind: "move", task, reason, from, before };
    }
  }
}
