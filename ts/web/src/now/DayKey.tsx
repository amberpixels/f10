import type { ComponentChildren } from "preact";

import { Icon } from "../kit/Icon";
import { Tooltip } from "../kit/Tooltip";
import { href } from "../router";
import { taskTitle } from "../store";
import "./daykey.css";
import { type Item, moveWords, sizeWords } from "./order";

export const titleOf = (x: Item, project: string) => x.task.task?.title || taskTitle(project, x.id);

/** shortOf is a task's short name, or its title when the proposal gave it none. */
export const shortOf = (x: Item, project: string) => x.task.label || titleOf(x, project);

/** DayKey is the link to a task's page that a view draws. Hover and focus show what the drawing leaves out. */
export function DayKey(props: { item: Item; project: string; class: string; children: ComponentChildren }) {
  const { item: x, project } = props;
  const title = titleOf(x, project);
  const facts = `${sizeWords(x)}. ${moveWords(x.task)}`;
  return (
    <Tooltip
      repeatsLabel
      text={
        <span class="f-daytip">
          <span class="f-id">{x.id}</span>
          {title && <b>{title}</b>}
          <span class="f-muted">{facts}</span>
          {x.next && <span class="f-muted">Next in the order</span>}
        </span>
      }
    >
      {(trigger) => (
        <a
          {...trigger}
          class={`${props.class} f-${x.side}${x.next ? " nx" : ""}`}
          data-task={x.id}
          href={href("/task", { p: project, t: x.id })}
          aria-label={[`${x.n}`, [x.id, title].filter(Boolean).join(" "), facts, x.next && "Next in the order"].filter(Boolean).join(". ")}
        >
          {props.children}
        </a>
      )}
    </Tooltip>
  );
}

/** openFinished unfolds the finished tasks, for the mark that stands for them. */
function openFinished() {
  const fold = document.getElementById("now-finished");
  if (fold instanceof HTMLDetailsElement) fold.open = true;
}

/** FinishedMark stands for the tasks that landed, and opens their list. word is what they have in common. */
export function FinishedMark({ count, word }: { count: number; word: string }) {
  return (
    <a class="f-merged-mark" href="#now-finished" onClick={openFinished} aria-label={`${count} ${word}`}>
      <Icon name="check" size={18} class="f-ok" />
      <b>{count}</b>
    </a>
  );
}
