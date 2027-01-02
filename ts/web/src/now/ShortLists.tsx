import type { ComponentChildren } from "preact";
import { useState } from "preact/hooks";

import type { DayCandidate, DayTask } from "../../../gen/f10/v1/day_pb";
import { type ListServicesResponse, ServiceState } from "../../../gen/f10/v1/services_pb";
import { P, refusal, type Refusal } from "../api";
import { taskId } from "../day";
import { Button } from "../kit/Button";
import { Icon } from "../kit/Icon";
import { Notice } from "../kit/Notice";
import { addressOf, hostOf, up } from "../servers";
import { caller, can } from "../session";
import { hrefTo, serversOf } from "../store";
import { ExternalLink, TaskLink } from "../task/links";
import type { Place } from "../places";
import "../task/row.css";
import "./shortlists.css";

/** How many of the finished tasks Home lists. */
const FINISHED_SHOWN = 3;

/** ShortList is a few rows and the way to the page that has them all. */
function ShortList(props: { title: string; block: string; id?: string; project: string; all: string; page: Place; may: string; children: ComponentChildren }) {
  return (
    <section class="f-short" data-block={props.block} id={props.id}>
      <h2 class="part">{props.title}</h2>
      <ul class="f-tasks">{props.children}</ul>
      {can(caller.value, props.may) && (
        <p class="all">
          <a href={hrefTo(props.project, props.page)}>{props.all}</a>
        </p>
      )}
    </section>
  );
}

/** NextUp is the tasks a person can start now. start rejects with why one was not started. */
export function NextUp(props: { tasks: DayCandidate[]; project: string; start?: (task: string) => Promise<unknown> }) {
  const { tasks, project, start } = props;
  const [busy, setBusy] = useState("");
  // a task stays listed until the next read says it is started
  const [started, setStarted] = useState<string[]>([]);
  const [refused, setRefused] = useState<{ task: string; why: Refusal } | null>(null);
  if (tasks.length === 0) return null;
  const press = async (task: string) => {
    if (busy) return;
    setBusy(task);
    setRefused(null);
    try {
      await start!(task);
      setStarted((s) => [...s, task]);
    } catch (e) {
      setRefused({ task, why: refusal(e) });
    } finally {
      setBusy("");
    }
  };
  return (
    <ShortList title="Next up" block="candidates" project={project} all="All tasks" page={{ page: "tasks" }} may={P.candidates}>
      {tasks.map(({ task }) => {
        if (!task) return null;
        const { id } = task;
        return (
          <li key={id} class="f-row" data-task={id}>
            <TaskLink task={task} project={project} />
            {started.includes(id) ? (
              <span class="end f-muted">Started</span>
            ) : (
              start && (
                <span class="end">
                  <Button busy={busy === id} busyLabel="Starting" disabled={!!busy && busy !== id} aria-label={`Start ${id}`} onClick={() => void press(id)}>
                    Start
                  </Button>
                </span>
              )
            )}
            {refused?.task === id && (
              <div class="under">
                <Notice tone="bad" fix={refused.why.fix && `Fix: ${refused.why.fix}`}>
                  {refused.why.reason}
                </Notice>
              </div>
            )}
          </li>
        );
      })}
    </ShortList>
  );
}

/** An App is one thing that is up. url is empty while nothing answers there. */
type App = { key: string; name: string; task?: string; url: string; note: string };

/** appsUp is what is up: the tasks' apps, the shared ones, then what was started outside f10. */
export function appsUp(res: ListServicesResponse | null): App[] {
  if (!res) return [];
  return [
    ...[...res.runs, ...res.shared].filter(up).map((r) => {
      const ready = r.state === ServiceState.READY;
      return { key: `${r.task?.id} ${r.service}`, name: r.service, task: r.task?.id, url: ready ? r.url : "", note: ready ? "" : "starting" };
    }),
    ...res.outside.map((o) => ({ key: o.url, name: o.command, task: o.task?.id, url: o.url, note: "started outside f10" })),
  ];
}

export function RunningApps({ project }: { project: string }) {
  const apps = appsUp(serversOf());
  if (apps.length === 0) return null;
  return (
    <ShortList title="Running apps" block="apps" project={project} all="All apps" page={{ page: "apps" }} may={P.listServices}>
      {apps.map((a) => (
        <li key={a.key} class="f-row" data-app={a.name}>
          <span class="name">
            <b>{a.name}</b> {a.task && <TaskLink task={{ id: a.task }} project={project} inline idOnly />}
            {a.note && <small class="f-muted">{a.note}</small>}
          </span>
          <span class="end">
            {a.url && <ExternalLink href={addressOf(a.url)} icon="server" name={hostOf(a.url)} label={`${a.name}${a.task ? ` of ${a.task}` : ""}, at ${hostOf(a.url)}`} />}
          </span>
        </li>
      ))}
    </ShortList>
  );
}

/** JustFinished is the newest of the finished tasks, which Now lists oldest first. */
export function JustFinished({ tasks, project }: { tasks: DayTask[]; project: string }) {
  if (tasks.length === 0) return null;
  return (
    <ShortList title="Just finished" block="finished" id="now-finished" project={project} all="All finished tasks" page={{ page: "finished" }} may={P.finished}>
      {tasks
        .slice(-FINISHED_SHOWN)
        .reverse()
        .map((t) => (
          <li key={taskId(t)} class="f-row" data-task={taskId(t)}>
            <Icon name="check" size={16} class="f-ok" />
            {t.task && <TaskLink task={t.task} project={project} />}
          </li>
        ))}
    </ShortList>
  );
}
