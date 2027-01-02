import { useEffect, useRef } from "preact/hooks";

import type { ListServicesResponse, OutsideServer, ServiceRun } from "../../../gen/f10/v1/services_pb";
import { P } from "../api";
import { EmptyState } from "../kit/EmptyState";
import { Notice } from "../kit/Notice";
import { Skeleton } from "../kit/Skeleton";
import { back as goBack, navigate, rename, route } from "../router";
import { countLine, groupRuns, isPicked, logHref, type Picked, pickedIn, pickedOf } from "../servers";
import { ServerLog } from "../services/ServerLog";
import { OutsideRow, ServerRow } from "../services/ServerRow";
import { caller, can } from "../session";
import { onPhone, useFull } from "../shell/full";
import { PageHead } from "../shell/PageHead";
import { refreshServers, servers } from "../store";
import { TaskLink } from "../task/links";
import { cap } from "../task/progress";
import "../task/tasklist.css";

const keyOf = (p: Picked) => `${p.task}/${p.service}`;

/** ServersBody draws the three groups: each task's servers, the shared ones, the ones started outside. */
export function ServersBody(props: {
  res: ListServicesResponse;
  project: string;
  changed: () => void;
  picked: Picked | null;
  pick: (p: Picked) => void;
}) {
  const { res, project, picked, pick } = props;
  const row = (r: ServiceRun) => {
    const p = pickedOf(r);
    return <ServerRow key={keyOf(p)} run={r} project={project} changed={props.changed} log={{ open: isPicked(picked, r), toggle: () => pick(p) }} />;
  };
  const groups = groupRuns(res.runs);
  return (
    <div class="f-groups">
      {groups.length === 0 && res.declared.some((d) => !d.shared) && (
        <p class="none">No task has started an app. A task's page starts its own.</p>
      )}
      {groups.map((g) => (
        <section key={g.task?.id} class="f-group" data-group={g.task?.id}>
          <h3>{g.task && <TaskLink task={g.task} project={project} inline />}</h3>
          <ul class="f-servers">{g.rows.map(row)}</ul>
        </section>
      ))}
      {res.shared.length > 0 && (
        <section class="f-group" data-group="shared">
          <h3>Shared by every task</h3>
          <ul class="f-servers">{res.shared.map(row)}</ul>
        </section>
      )}
      {res.outside.length > 0 && (
        <section class="f-group" data-group="outside">
          <h3>Started outside f10</h3>
          <ul class="f-servers">
            {res.outside.map((o) => (
              <OutsideRow key={`${o.pid}:${o.port}`} server={o} project={project} />
            ))}
          </ul>
        </section>
      )}
    </div>
  );
}

// a server started outside raises no event, so the page also reads on a timer
const POLL_MS = 5000;

export function ServersView({ project }: { project: string }) {
  const got = servers.value?.project === project ? servers.value : null;
  const res = got?.res ?? null;
  // the open log is in the address, so Back closes it and a task's page can link to it
  const named = pickedIn(route.value.q);
  const picked = named && can(caller.value, P.serviceLogs) ? named : null;
  const open = picked ? keyOf(picked) : "";
  useFull(!!open);

  useEffect(() => {
    if (!project.trim()) return;
    void refreshServers(project);
    const t = setInterval(() => {
      if (document.visibilityState === "visible") void refreshServers(project);
    }, POLL_MS);
    return () => clearInterval(t);
  }, [project]);

  const page = useRef<HTMLDivElement>(null);
  /** The log opened from the list on a phone, over an entry of its own in the history. */
  const pushed = useRef("");
  const was = useRef("");
  useEffect(() => {
    const before = was.current;
    was.current = open;
    if (before === open) return;
    const log = page.current?.querySelector<HTMLElement>(".f-serverlog");
    // on a narrow window the log stands over a list that may be scrolled
    if (!onPhone()) return log?.scrollIntoView?.({ block: "nearest" });
    const back = page.current?.querySelector<HTMLElement>(`[data-server="${CSS.escape(before)}"] [data-key=log]`);
    (open ? log?.querySelector<HTMLElement>("h2") : (back ?? page.current?.querySelector<HTMLElement>("h1")))?.focus();
  }, [open]);

  const pick = (p: Picked) => {
    if (keyOf(p) === open) return rename(logHref(project, null));
    if (!onPhone()) return rename(logHref(project, p));
    pushed.current = keyOf(p);
    navigate(logHref(project, p));
  };
  const back = () => {
    if (pushed.current === open) goBack();
    else rename(logHref(project, null));
  };

  const run = res && picked ? [...res.runs, ...res.shared].find((r) => isPicked(picked, r)) : undefined;
  const none = !!res && res.declared.length + res.runs.length + res.shared.length + res.outside.length === 0;
  return (
    <div ref={page} class={open ? "f-serverpage one" : "f-serverpage"}>
      <PageHead title="Apps" line={res ? countLine(res) : !got?.error && <Skeleton of="line" quiet />} />
      {got?.error && <Notice tone="bad">The apps were not read: {got.error}</Notice>}
      {res?.notes.map((n) => (
        <Notice key={n} tone="warn">
          {cap(n)}
        </Notice>
      ))}
      <div class="cols">
        <div class="servers">
          {!res && !got?.error && project.trim() && <Skeleton of="rows" ends={[198]} />}
          {none && (
            <EmptyState title="This project declares no app">
              An app is declared under the <code>services</code> key of <code>project.md</code>.
            </EmptyState>
          )}
          {res && !none && (
            <ServersBody res={res} project={project} changed={() => void refreshServers(project)} picked={picked} pick={pick} />
          )}
        </div>
        {picked && <ServerLog key={open} project={project} picked={picked} run={run?.run ?? ""} back={back} />}
      </div>
    </div>
  );
}

/** CardServices is a task's servers on its own page: the same rows, with each log a link to the Apps page. */
export function CardServices(props: { runs: ServiceRun[]; outside: OutsideServer[]; project: string; changed: () => void }) {
  const { runs, outside, project, changed } = props;
  if (runs.length === 0 && outside.length === 0) return null;
  const lists = can(caller.value, P.listServices);
  return (
    <section class="part">
      <h2>Apps</h2>
      <ul class="f-servers">
        {runs.map((r) => {
          const p = pickedOf(r);
          return <ServerRow key={keyOf(p)} run={r} project={project} changed={changed} log={lists ? { href: logHref(project, p) } : undefined} alone />;
        })}
        {outside.map((o) => (
          <OutsideRow key={`${o.pid}:${o.port}`} server={o} project={project} />
        ))}
      </ul>
    </section>
  );
}
