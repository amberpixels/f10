import type { ComponentChildren } from "preact";

import type { DayTask } from "../../../gen/f10/v1/day_pb";
import { anchor, sizeText, taskId } from "../day";
import { IconButton } from "../kit/Button";
import { Fold } from "../kit/Fold";
import "../kit/panel.css";
import "../kit/tone.css";
import { hrefTo, taskTitle } from "../store";
import { PrLink, TrackerLink } from "../task/links";
import { GuessNote, MoveLine } from "../task/Mover";
import { NoteText } from "../task/NoteText";
import { cap, STEPS } from "../task/progress";
import { Steps } from "../task/Steps";
import type { Line } from "../task/TaskRow";
import { ownGroup } from "./lines";
import "./nexttask.css";

/** OldNote folds away a note whose facts have all cleared. */
export function OldNote({ task }: { task: DayTask }) {
  if (!task.note || !task.noteOutdated) return null;
  return (
    <Fold summary="A note that is no longer true">
      <s class="f-muted">{task.note}</s>
    </Fold>
  );
}

/**
 * NextTask is the first task of Now on the reader's move, the one panel
 * of the page. first says that it is also next in the order. children
 * open under its keys.
 */
export function NextTask(props: {
  task: DayTask;
  project: string;
  first: boolean;
  /** why is the reason the task's group gives. */
  why?: string;
  lines: Line[];
  /** action is the primary key, and later what puts the task off. */
  action?: ComponentChildren;
  later?: ComponentChildren;
  onEdit?: () => void;
  editing?: boolean;
  children?: ComponentChildren;
}) {
  const { task: t, project, lines } = props;
  const id = taskId(t);
  const title = t.task?.title || taskTitle(project, id);
  const size = sizeText(t.additions, t.deletions);
  const why = [cap(ownGroup(t)), cap(props.why ?? "")].filter(Boolean).join(": ");
  return (
    <section class="f-tabbed f-next" id={anchor(id)} data-task={id} aria-label={props.first ? "Next: your move" : "Your move"}>
      <span class="tab" aria-hidden="true">
        {props.first ? "Next: your move" : "Your move"}
      </span>
      <div class="f-panel">
        <div class="what">
          <a data-ref="task" href={hrefTo(project, { page: "task", task: id })}>
            <span class="f-id">{id}</span>
            {title && <h2 class="t">{title}</h2>}
          </a>
          {t.progress && <MoveLine progress={t.progress} mine project={project} under="you" />}
          {why && <span class="f-muted">{why}</span>}
          <span class="lines">
            <GuessNote progress={t.progress} />
            {lines.map((l, i) => (
              <span key={i} class={l.tone === "text" ? undefined : `f-${l.tone ?? "muted"}`}>
                {l.text}
              </span>
            ))}
          </span>
        </div>
        {t.note && !t.noteOutdated && <p><NoteText text={t.note} project={project} own={id} /></p>}
        <OldNote task={t} />
        <div class="keys">
          {props.action}
          {props.later}
          {props.onEdit && (
            <IconButton icon="more" label={`Edit ${title || id}`} aria-expanded={!!props.editing} data-key="edit" onClick={props.onEdit} />
          )}
          <span class="links">
            {t.progress && STEPS.includes(t.progress.step) && <Steps progress={t.progress} mine />}
            {size && <span class="f-muted">{size} lines</span>}
            {t.pr && <PrLink pr={t.pr} />}
            {t.task && <TrackerLink task={t.task} />}
          </span>
        </div>
        {props.children}
      </div>
    </section>
  );
}
