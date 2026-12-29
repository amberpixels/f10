import type { ComponentChildren } from "preact";

import { Mark } from "./Mover";
import { type Side, sideOf } from "./progress";
import "./tasklist.css";
import { type Line, type TaskItem, TaskRow } from "./TaskRow";

const GROUPS: [Side, string][] = [
  ["you", "Your move"],
  ["agent", "With agents"],
  ["wait", "Waiting on others"],
  ["none", "No move known"],
];

/** SIDES is the order of the groups, for a page that cuts its rows before it draws them. */
export const SIDES: Side[] = GROUPS.map(([side]) => side);

/**
 * TaskList is tasks by whose move it is, the given order kept inside each
 * group, and no empty group. It is for open tasks: a done one owes no move,
 * so a page folds those itself. flat is one list in the given order, each
 * row saying whose move it is. The functions give each row its parts.
 */
export function TaskList<T extends TaskItem>(props: {
  tasks: T[];
  project: string;
  flat?: boolean;
  lines?: (t: T) => Line[];
  action?: (t: T) => ComponentChildren;
  onEdit?: (t: T) => (() => void) | undefined;
  editing?: (t: T) => boolean;
  id?: (t: T) => string;
  children?: (t: T) => ComponentChildren;
}) {
  const { tasks, project, flat, lines, action, onEdit, editing, id, children } = props;
  const list = (rows: T[], side?: Side) => (
    <ul class="f-tasks">
      {rows.map((t) => (
        <TaskRow
          key={t.task?.id ?? t.pr?.number ?? t.title}
          id={id?.(t)}
          item={t}
          project={project}
          under={side}
          lines={lines?.(t)}
          action={action?.(t)}
          onEdit={onEdit?.(t)}
          editing={editing?.(t)}
        >
          {children?.(t)}
        </TaskRow>
      ))}
    </ul>
  );
  if (flat) return list(tasks);
  return (
    <div class="f-groups">
      {GROUPS.map(([side, name]) => {
        const rows = tasks.filter((t) => sideOf(t.progress, t.mine) === side);
        if (rows.length === 0) return null;
        return (
          <section key={side} class="f-group" data-side={side} aria-label={name}>
            <h3>
              <Mark side={side} />
              {name} <span class="n">{rows.length}</span>
            </h3>
            {list(rows, side)}
          </section>
        );
      })}
    </div>
  );
}
