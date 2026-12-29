import type { ComponentChildren } from "preact";

import type { FollowedSource } from "../../../gen/f10/v1/events_pb";
import { ago, clockTime } from "../format";
import { Notice } from "../kit/Notice";
import { href } from "../router";
import "./common.css";
import { prNumber } from "../task/links";
import { failing, prTitle, sourceOf, sources, taskTitle } from "../store";

/** What TaskLink needs of a task: the proto's TaskRef, or an id alone. */
export type TaskLike = { id: string; title?: string; url?: string };

/** What PrLink needs of a request: the proto's PrRef, or its address alone. */
export type PrLike = { number?: number; title?: string; url?: string };

/**
 * TaskName draws a task name first and id second. It and PrName are the
 * only code that prints a task id or a request number, so no page shows one
 * bare while its title is known. A title the caller lacks is looked up
 * among the ones a board or a card already brought.
 */
export function TaskName({ task, project }: { task: TaskLike; project: string }) {
  const title = task.title || taskTitle(project, task.id);
  return (
    <span class="ref" data-ref="task">
      {title && <span class="ref-name">{title}</span>}
      <span class={title ? "ref-id" : "ref-name"}>{task.id}</span>
    </span>
  );
}

/** TaskLink is a task by name, opening its card. */
export function TaskLink({ task, project }: { task: TaskLike; project: string }) {
  return (
    <a class="ref-link" href={href("/task", { p: project, t: task.id })}>
      <TaskName task={task} project={project} />
    </a>
  );
}

export { prNumber };

/** With bare set the title is left out, where the line beside it already says it. */
export function PrName({ pr, project, bare }: { pr: PrLike; project: string; bare?: boolean }) {
  const n = prNumber(pr);
  const title = bare ? "" : pr.title || prTitle(project, n);
  const label = n ? `PR #${n}` : "PR";
  return (
    <span class="ref" data-ref="pr">
      {title && <span class="ref-name">{title}</span>}
      <span class={title || bare ? "ref-id" : "ref-name"}>{label}</span>
    </span>
  );
}

/** PrLink is a request by name, opening on its host. With no address it is plain text. */
export function PrLink({ pr, project, bare }: { pr: PrLike; project: string; bare?: boolean }) {
  if (!pr.url) return <PrName pr={pr} project={project} bare={bare} />;
  return (
    <a class="ref-link" href={pr.url} target="_blank" rel="noopener noreferrer">
      <PrName pr={pr} project={project} bare={bare} />
    </a>
  );
}

/** TaskList draws several tasks as one line, each name first. */
export function TaskList({ tasks, project }: { tasks: TaskLike[]; project: string }) {
  return (
    <>
      {tasks.map((t, i) => (
        <span key={t.id}>
          {i > 0 && ", "}
          <TaskLink task={t} project={project} />
        </span>
      ))}
    </>
  );
}

export function Section(props: { title: string; children: ComponentChildren; aside?: ComponentChildren }) {
  return (
    <section class="section">
      <header class="section-head">
        <h2>{props.title}</h2>
        {props.aside}
      </header>
      {props.children}
    </section>
  );
}

/** What each source's facts are called on a card. */
const SOURCE_FACT = { host: "request", tracker: "status" } as const;

/** sourceLine says what is wrong with a failing source, and for a rate limit when reading resumes. */
export function sourceLine(s: FollowedSource, now = Date.now()): string {
  const last = s.answeredAt ? `Showing what it said ${ago(s.answeredAt, now)}.` : "It has not been read yet.";
  if (s.limitedUntil) return `The ${s.name} is rate limited until ${clockTime(s.limitedUntil)}. ${last}`;
  return `The ${s.name} was not read: ${s.error.replace(/\.$/, "")}. ${last}`;
}

/** SourceNotice is one line per failing source of the project, and nothing while every source answers. */
export function SourceNotice() {
  const bad = sources.value.filter(failing);
  if (bad.length === 0) return null;
  return (
    <div class="f-notices">
      {bad.map((s) => (
        <Notice key={s.name} tone="warn">
          {sourceLine(s)}
        </Notice>
      ))}
    </div>
  );
}

/**
 * StaleTag marks a card's fact as old while its source is failing, with how
 * long ago the source last answered. It draws nothing while the source answers.
 */
export function StaleTag({ source }: { source: "host" | "tracker" }) {
  const s = sourceOf(source);
  if (!failing(s)) return null;
  return (
    <span class="tag stale">
      {SOURCE_FACT[source]} {s?.answeredAt ? `read ${ago(s.answeredAt)}` : "not read yet"}
    </span>
  );
}
