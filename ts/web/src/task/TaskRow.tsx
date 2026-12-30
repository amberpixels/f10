import type { ComponentChildren } from "preact";

import type { Progress, Row } from "../../../gen/f10/v1/board_pb";
import { IconButton } from "../kit/Button";
import type { Tone } from "../kit/Tag";
import "../kit/tone.css";
import { PlainName, PrLink, type PrLike, TaskLink, type TaskLike, TrackerLink } from "./links";
import { GuessNote, MoveLine } from "./Mover";
import type { Side } from "./progress";
import "./row.css";
import { Steps } from "./Steps";

/** What a row draws. The Day's tasks, the candidates and a bundle's members are one as they come. */
export type TaskItem = {
  task?: TaskLike;
  /** The name of a request that names no task. A row with a task leaves it out. */
  title?: string;
  pr?: PrLike;
  progress?: Progress;
  /** The row is the reader's, so a move that names nobody is theirs. */
  mine?: boolean;
};

/** An extra fact under the move: what must land first, a closing window, a note. */
export type Line = { text: ComponentChildren; tone?: Tone | "text" };

/** rowTask is a board's row as an item. The row of a request with no task goes by the request's title. */
export function rowTask(r: Row): TaskItem {
  const task = r.task?.ref ?? (r.key && !/^[#!]/.test(r.key) ? { id: r.key } : undefined);
  const pr = r.where?.pr;
  return { task, title: task ? undefined : pr?.title || r.key, pr, progress: r.progress, mine: r.mine };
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
  /** What onEdit opened is open now. */
  editing?: boolean;
  /** The row's place in the page, for a link to it. */
  id?: string;
  children?: ComponentChildren;
}) {
  const { item, project, under, lines = [], action, onEdit, editing, id, children } = props;
  const { task, title, pr, progress, mine } = item;
  if (!task && !title) return null;
  const second = (
    <>
      {progress && <MoveLine progress={progress} mine={mine} project={project} under={under} />}
      <GuessNote progress={progress} />
      {lines.map((l, i) => (
        <span key={i} class={l.tone === "text" ? undefined : `f-${l.tone ?? "muted"}`}>
          {l.text}
        </span>
      ))}
    </>
  );
  return (
    <li class="f-row" id={id} data-task={task?.id}>
      {task ? (
        <TaskLink task={task} project={project}>
          {second}
        </TaskLink>
      ) : (
        <PlainName title={title!}>{second}</PlainName>
      )}
      <Steps progress={progress} mine={mine} />
      <span class="links">
        {pr && <PrLink pr={pr} />}
        {task && <TrackerLink task={task} compact />}
      </span>
      <span class="keys">
        <span class="act">{action}</span>
        {onEdit && <IconButton icon="more" label={`Edit ${task?.title || task?.id || title}`} aria-expanded={!!editing} data-key="edit" onClick={onEdit} />}
      </span>
      {children && <div class="under">{children}</div>}
    </li>
  );
}
