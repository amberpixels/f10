import type { Timestamp } from "@bufbuild/protobuf/wkt";

import type { Progress } from "../../../gen/f10/v1/board_pb";
import { dayWord } from "../format";
import { CopyKey } from "./CopyKey";
import { ExternalLink, PrLink, type PrLike, type TaskLike, TrackerLink } from "./links";
import { STEPS } from "./progress";
import { Steps } from "./Steps";
import "./taskheader.css";

/** TaskPlaces is where else a task lives: its tracker, its request, and its servers that are up. */
export function TaskPlaces({ task, pr, servers }: { task: TaskLike; pr?: PrLike; servers: string[] }) {
  return (
    <div class="places">
      <TrackerLink task={task} />
      {pr && <PrLink pr={pr} />}
      {servers.map((url) => (
        <ExternalLink key={url} href={url} icon="server" name={url.replace(/^https?:\/\//, "").replace(/\/$/, "")} />
      ))}
    </div>
  );
}

/** TaskHeader is the top of a task's page: its id and title, its places outside f10, and how far it is. */
export function TaskHeader(props: {
  task: TaskLike;
  back: { href: string; label: string };
  pr?: PrLike;
  /** The addresses of the task's servers that are up. */
  servers: string[];
  progress?: Progress;
  created?: Timestamp;
}) {
  const { task, back, pr, servers, progress, created } = props;
  const at = progress?.step ?? "";
  // the tracker gives a date with no time, which is one day off in the west unless it is read as UTC
  const dates: Record<string, string> = created ? { idea: dayWord(created, Date.now(), "UTC") } : {};
  if (at && at !== STEPS[STEPS.length - 1]) dates[at] = "Now";
  return (
    <header class="f-taskhead">
      <a class="f-back" data-opens="page" href={back.href}>
        {back.label}
      </a>
      <div>
        {task.title && (
          <span class="id" data-ref="task">
            <span class="f-id">{task.id}</span>
            <CopyKey text={task.id} label="Copy the id" />
          </span>
        )}
        <h1>{task.title || task.id}</h1>
      </div>
      <TaskPlaces task={task} pr={pr} servers={servers} />
      <Steps progress={progress} mine wide dates={dates} />
      {progress?.guessed && <p class="f-small f-muted">Commits after the review are not counted here.</p>}
    </header>
  );
}
