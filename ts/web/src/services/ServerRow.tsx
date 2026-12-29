import { useLayoutEffect, useRef, useState } from "preact/hooks";

import type { OutsideServer, ServiceRun } from "../../../gen/f10/v1/services_pb";
import { P, refusal, type Refusal } from "../api";
import { Button, KeyLink } from "../kit/Button";
import { Notice } from "../kit/Notice";
import { Tag } from "../kit/Tag";
import { addressOf, hostOf, isPicked, newest, pickedOf, stateTag, up, whoWhen } from "../servers";
import { caller, can } from "../session";
import { api } from "../store";
import { ExternalLink, TaskLink } from "../task/links";
import { cap } from "../task/progress";
import "./serverrow.css";

/** Where a row's log opens: beside the list, or on the Servers page. */
export type LogKey = { open: boolean; toggle: () => void } | { href: string };

const ACTS = {
  start: { word: "Start", busy: "Starting" },
  stop: { word: "Stop", busy: "Stopping" },
  restart: { word: "Restart", busy: "Restarting" },
};
type Act = keyof typeof ACTS;

type Named = { project: string; task: string; services: string[] };
const calls: Record<Act, (n: Named) => Promise<{ runs: ServiceRun[] }>> = {
  start: (n) => api.services.startService(n),
  stop: (n) => api.services.stopService(n),
  restart: (n) => api.services.restartService(n),
};

/**
 * ServerRow is one server: its state, who started it, its address and its
 * keys. A key is left out for a token that cannot use it. alone is a row
 * with no group over it, which then says that every task shares the server.
 */
export function ServerRow(props: { run: ServiceRun; project: string; changed: () => void; log?: LogKey; alone?: boolean }) {
  const { run: listed, project, log, alone } = props;
  const c = caller.value;
  const [busy, setBusy] = useState<Act | "">("");
  const [error, setError] = useState<Refusal | null>(null);
  const [answer, setAnswer] = useState<{ run: ServiceRun; before: string } | null>(null);
  const run = newest(listed, answer?.run ?? null, answer?.before ?? "");
  const on = up(run);
  const name = pickedOf(run);

  // read before the row is drawn again, since a key that goes takes the focus with it
  const row = useRef<HTMLLIElement>(null);
  const held = !!row.current?.contains(document.activeElement);
  useLayoutEffect(() => {
    if (!held || document.activeElement !== document.body) return;
    const to = ["main", "log", "name"].map((k) => row.current?.querySelector<HTMLElement>(`[data-key=${k}]`)).find(Boolean);
    to?.focus();
  });

  const act = async (what: Act) => {
    setBusy(what);
    setError(null);
    try {
      const res = await calls[what]({ project, task: name.task, services: [name.service] });
      const now = res.runs?.find((r) => isPicked(name, r));
      if (now) setAnswer({ run: now, before: run.run });
    } catch (e) {
      setError(refusal(e));
    }
    setBusy("");
    props.changed();
  };

  const where = `${name.service}, ${name.task || "shared"}`;
  const key = (what: Act, id: string, quiet?: boolean) => (
    <Button
      key={id}
      data-key={id}
      kind={quiet ? "quiet" : undefined}
      busy={busy === what}
      busyLabel={ACTS[what].busy}
      disabled={!!busy && busy !== what}
      aria-label={`${busy === what ? ACTS[what].busy : ACTS[what].word} ${where}`}
      onClick={() => void act(what)}
    >
      {ACTS[what].word}
    </Button>
  );
  const main: Act = on ? "restart" : "start";
  const tag = stateTag(run);
  const facts = [
    alone && !name.task && "Shared by every task",
    whoWhen(run),
    !on && run.port > 0 && `Port ${run.port}`,
  ].filter(Boolean);

  return (
    <li ref={row} class="f-server" data-service={name.service} data-server={`${name.task}/${name.service}`}>
      <b data-key="name" tabIndex={-1}>
        {name.service}
      </b>
      <Tag tone={tag.tone} icon={tag.icon}>
        {tag.word}
      </Tag>
      <span class="facts">{facts.join(". ")}</span>
      {on && <ExternalLink href={addressOf(run.url)} icon="server" name={hostOf(run.url)} label={`${name.service} at ${hostOf(run.url)}`} />}
      <span class="keys">
        {run.declared && can(c, on ? P.restartService : P.startService) && key(main, "main")}
        {on && can(c, P.stopService) && key("stop", "stop", true)}
        {run.run && log && can(c, P.serviceLogs) && (
          "href" in log ? (
            <KeyLink key="log" data-key="log" kind="quiet" href={log.href} aria-label={`Log of ${where}`}>
              Log
            </KeyLink>
          ) : (
            <Button key="log" data-key="log" kind="quiet" aria-pressed={log.open} aria-label={`Log of ${where}`} onClick={log.toggle}>
              Log
            </Button>
          )
        )}
      </span>
      {run.note && <p>{cap(run.note)}</p>}
      {!run.declared && <p>The project no longer declares this server.</p>}
      {error && (
        <div class="said">
          <Notice tone="bad" fix={error.fix}>
            {cap(error.reason)}
          </Notice>
        </div>
      )}
    </li>
  );
}

/** OutsideRow is a server nobody started through f10: its address and what runs it, with no log and no key. */
export function OutsideRow({ server, project }: { server: OutsideServer; project: string }) {
  return (
    <li class="f-server" data-outside={server.port}>
      <b>{server.command || "A process"}</b>
      <Tag icon="server">Started outside f10</Tag>
      <span class="facts">
        {server.task ? <TaskLink task={server.task} project={project} inline /> : "Main checkout"}, pid {server.pid} in {server.dir}. It has no log here
      </span>
      <ExternalLink href={addressOf(server.url)} icon="server" name={hostOf(server.url)} />
    </li>
  );
}
