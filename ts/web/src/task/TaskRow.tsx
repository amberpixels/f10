import type { ComponentChildren } from "preact";

import type { Progress, Row } from "../../../gen/f10/v1/board_pb";
import { IconButton } from "../kit/Button";
import type { Tone } from "../kit/Tag";
import "../kit/tone.css";
import { PrLink, type PrLike, TaskLink, type TaskLike, TrackerLink } from "./links";
import { MoveLine } from "./Mover";
import type { Side } from "./progress";
import "./row.css";
import { Steps } from "./Steps";

/** What a row draws. The Day's tasks, the candidates and a bundle's members are one as they come. */
export type TaskItem = {
  task?: TaskLike;
  pr?: PrLike;
  progress?: Progress;
  /** The row is the reader's, so a move that names nobody is theirs. */
  mine?: boolean;
};

/** An extra fact under the move: what must land first, a closing window, a note. */
export type Line = { text: ComponentChildren; tone?: Tone | "text" };

/** rowTask is a board's row as an item, undefined for the row of a request with no task. */
export function rowTask(r: Row): TaskItem | undefined {
  const task = r.task?.ref ?? (r.key && !/^[#!]/.test(r.key) ? { id: r.key } : undefined);
  return task && { task, pr: r.where?.pr, progress: r.progress, mine: r.mine };
}

/**
 * TaskRow is one task in a list: what it is and whose move, how far, where
 * else it lives, and the one thing to do. children open under it, across
 * the row. under is the group the row stands in.
 */
export function TaskRow(props: {
  item: TaskItem;
  project: string;
  under?: Side;
  lines?: Line[];
  action?: ComponentChildren;
  onEdit?: () => void;
  children?: ComponentChildren;
}) {
  const { item, project, under, lines = [], action, onEdit, children } = props;
  const { task, pr, progress, mine } = item;
  if (!task) return null;
  const moves = progress && (progress.mover || progress.move);
  return (
    <li class="f-row" data-task={task.id}>
      <TaskLink task={task} project={project}>
        {(moves || lines.length > 0) && (
          <>
            {moves && <MoveLine progress={progress} mine={mine} project={project} under={under} />}
            {lines.map((l, i) => (
              <span key={i} class={l.tone === "text" ? undefined : `f-${l.tone ?? "muted"}`}>
                {l.text}
              </span>
            ))}
          </>
        )}
      </TaskLink>
      <Steps progress={progress} mine={mine} />
      <span class="links">
        {pr && <PrLink pr={pr} />}
        <TrackerLink task={task} compact />
      </span>
      <span class="act">{action}</span>
      {onEdit && <IconButton icon="more" label={`Edit ${task.title || task.id}`} onClick={onEdit} />}
      {children && <div class="under">{children}</div>}
    </li>
  );
}
