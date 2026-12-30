import type { Artifact } from "../../../gen/f10/v1/artifacts_pb";
import { useLayoutEffect, useState } from "preact/hooks";

import { P } from "../api";
import { Notice } from "../kit/Notice";
import { Skeleton } from "../kit/Skeleton";
import { caller, can } from "../session";
import { useSurface } from "../shell/surface";
import { CopyKey } from "../task/CopyKey";
import { FileList } from "../task/FileList";
import { GuessNote, Mover } from "../task/Mover";
import { Steps } from "../task/Steps";
import { TaskPlaces } from "../task/TaskHeader";
import "../task/taskpage.css";
import { Details, fileHref, hasFiles, Part, serversOf, TaskText, TrackerFacts, useTaskRead, waitsOf } from "./Task";

/**
 * TaskBrief is a task that something only mentions, in short: how far it is,
 * whose move, its facts, its text and its files. It changes nothing, because
 * a task is worked on on its own page.
 */
export function TaskBrief({ root, task }: { root: string; task: string }) {
  const c = caller.value;
  const [again, setAgain] = useState(0);
  const { got, tracker } = useTaskRead(root, task, again);
  const card = got?.card ?? null;
  const tracked = tracker?.task;
  const ref = {
    id: card?.task?.id || task,
    title: card?.task?.title || tracked?.ref?.title,
    url: card?.task?.url || tracked?.ref?.url,
  };
  const on = useSurface();
  useLayoutEffect(() => on.title(ref.title || ref.id), [ref.title, ref.id]);
  const waiting = can(c, P.card) && !got;
  const p = card?.progress;
  return (
    <article class="f-taskpage" data-brief={ref.id}>
      <header class="f-taskhead">
        {ref.title && (
          <span class="id" data-ref="task">
            <span class="f-id">{ref.id}</span>
            <CopyKey text={ref.id} label="Copy the id" />
          </span>
        )}
        <TaskPlaces task={ref} pr={card?.pr} servers={serversOf(card)} />
        <Steps progress={p} mine wide />
        {p && <Mover progress={p} mine project={root} />}
        <GuessNote progress={p} />
      </header>
      {got?.error && <Notice tone="bad">The task was not read: {got.error}</Notice>}
      {waiting && <Skeleton of="text" rows={6} />}
      {card && (
        <Part title="Details">
          <Details card={card} project={root} waits={waitsOf(card)} readOnly />
        </Part>
      )}
      {tracked && <TrackerFacts task={tracked} url={ref.url ?? ""} shown={[ref.url ?? "", tracked.ref?.url ?? "", tracked.ref?.apiUrl ?? "", card?.pr?.url ?? ""]} />}
      {tracker && !waiting && <TaskText read={tracker} open again={() => setAgain((n) => n + 1)} />}
      {hasFiles(card) && (
        <Part title="Files">
          <FileList card={card!} href={(a: Artifact) => fileHref(root, task, a)} />
        </Part>
      )}
    </article>
  );
}
