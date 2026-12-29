import { Code, ConnectError } from "@connectrpc/connect";
import { useEffect, useRef, useState } from "preact/hooks";

import type { ListServicesResponse, OutsideServer, ServiceRun } from "../../../gen/f10/v1/services_pb";
import { message, P } from "../api";
import { ago } from "../format";
import { href } from "../router";
import { addressOf, appendLog, groupRuns, stateClass, stateWord, up } from "../servers";
import { caller, can } from "../session";
import { api, bound, projects, refreshServers, servers, serversChanged, setProject } from "../store";
import { ProjectPicker, Section, TaskLink, usePickedProject } from "./common";

/** A Picked names the service whose log is open: its task's id, empty for a shared one, and its name. */
export type Picked = { task: string; service: string };

const same = (p: Picked | null, r: ServiceRun) => !!p && p.service === r.service && p.task === (r.task?.id ?? "");

/** Address is a service's address as a link, in a tab of its own. */
export function Address({ url }: { url: string }) {
  const at = addressOf(url);
  if (!at) return null;
  return (
    <a href={at} target="_blank" rel="noopener noreferrer">
      {at.replace(/^https?:\/\//, "")}
    </a>
  );
}

/**
 * ServiceRow is one service: its state, its address and what can be done
 * with it. Each action is hidden from a token that cannot call it.
 */
export function ServiceRow(props: {
  run: ServiceRun;
  project: string;
  changed: () => void;
  picked?: boolean;
  pick?: () => void;
}) {
  const { run, project } = props;
  const c = caller.value;
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const task = run.task?.id ?? "";

  const act = (word: string, call: () => Promise<unknown>) => {
    setBusy(word);
    setError("");
    call()
      .catch((e) => setError(message(e)))
      .finally(() => {
        setBusy("");
        props.changed();
      });
  };
  const names = { project, task, services: [run.service] };

  return (
    <li class={`service-row ${props.picked ? "on" : ""}`} data-service={run.service}>
      <div class="run-head">
        <strong>{run.service}</strong>
        <span class={`tag ${stateClass(run)}`}>{stateWord(run)}</span>
        {up(run) && <Address url={run.url} />}
        {!up(run) && run.port > 0 && <span class="muted small">port {run.port}</span>}
        {run.run && run.startedBy && (
          <span class="muted small">
            by {run.startedBy} {ago(run.startedAt)}
          </span>
        )}
      </div>
      {run.note && <p class="muted small">{run.note}</p>}
      {!run.declared && <p class="muted small">The project no longer declares this service.</p>}
      <div class="service-actions">
        {!up(run) && run.declared && can(c, P.startService) && (
          <button disabled={!!busy} onClick={() => act("start", () => api.services.startService(names))}>
            {busy === "start" ? "Starting…" : "Start"}
          </button>
        )}
        {up(run) && can(c, P.stopService) && (
          <button disabled={!!busy} onClick={() => act("stop", () => api.services.stopService(names))}>
            {busy === "stop" ? "Stopping…" : "Stop"}
          </button>
        )}
        {up(run) && run.declared && can(c, P.restartService) && (
          <button disabled={!!busy} onClick={() => act("restart", () => api.services.restartService(names))}>
            {busy === "restart" ? "Restarting…" : "Restart"}
          </button>
        )}
        {run.run && props.pick && can(c, P.serviceLogs) && (
          <button class="link" aria-pressed={!!props.picked} onClick={props.pick}>
            {props.picked ? "Log shown" : "Log"}
          </button>
        )}
      </div>
      {error && <p class="error">{error}</p>}
    </li>
  );
}

/** OutsideRow is a server nobody started through f10: its address and what runs it, with no log and no action. */
export function OutsideRow({ server, project }: { server: OutsideServer; project: string }) {
  return (
    <li class="service-row" data-outside={server.port}>
      <div class="run-head">
        <strong>{server.command || "a process"}</strong>
        <span class="tag">started outside f10</span>
        <Address url={server.url} />
        {server.task ? <TaskLink task={server.task} project={project} /> : <span class="muted small">main checkout</span>}
      </div>
      <p class="muted small">
        pid {server.pid} in {server.dir}. No log: it was not started through f10.
      </p>
    </li>
  );
}

/** LOG_RETRY_MS is how long a followed log waits before it asks again. */
export const LOG_RETRY_MS = 2000;

/** logRefused reports an answer that asking again would not change. */
export function logRefused(e: unknown): boolean {
  const code = ConnectError.from(e).code;
  return [Code.NotFound, Code.InvalidArgument, Code.PermissionDenied, Code.Unauthenticated, Code.Unimplemented].includes(code);
}

/**
 * LogPane follows one service's log. It keeps to the newest line until the
 * person scrolls up, and starts again when another service is picked.
 */
export function LogPane({ project, picked }: { project: string; picked: Picked }) {
  const [text, setText] = useState("");
  const [error, setError] = useState("");
  const box = useRef<HTMLPreElement>(null);
  // false once the person scrolled up: new lines then leave the view alone
  const pinned = useRef(true);

  useEffect(() => {
    const ctl = new AbortController();
    setText("");
    setError("");
    pinned.current = true;
    void (async () => {
      // where the log stood, so a stream that breaks goes on from there
      let run = "";
      let offset = 0n;
      while (!ctl.signal.aborted) {
        try {
          const stream = api.services.watchServiceLogs(
            { project, task: picked.task, service: picked.service, tail: run ? 0 : 500, follow: true, run, offset },
            { signal: ctl.signal },
          );
          for await (const piece of stream) {
            setError("");
            setText((was) => appendLog(was, piece.text));
            run = piece.run;
            offset = piece.offset;
          }
        } catch (e) {
          if (ctl.signal.aborted) return;
          setError(message(e));
          // a refusal stays refused. A daemon that went away comes back, and the server never stopped
          if (logRefused(e)) return;
        }
        await new Promise((r) => setTimeout(r, LOG_RETRY_MS));
      }
    })();
    return () => ctl.abort();
  }, [project, picked.task, picked.service]);

  useEffect(() => {
    const el = box.current;
    if (el && pinned.current) el.scrollTop = el.scrollHeight;
  }, [text]);

  return (
    <div class="card service-log" data-log={picked.service}>
      <div class="run-head">
        <strong>{picked.service}</strong>
        <span class="muted small">{picked.task || "shared"}</span>
      </div>
      {error && <p class="error">{error}</p>}
      <pre
        ref={box}
        onScroll={(e) => {
          const el = e.target as HTMLPreElement;
          pinned.current = el.scrollHeight - el.scrollTop - el.clientHeight < 24;
        }}
      >
        {text || (error ? "" : "No output yet.")}
      </pre>
    </div>
  );
}

/** ServersBody draws the three groups: each task's services, the shared ones, the servers started outside. */
export function ServersBody(props: {
  res: ListServicesResponse;
  project: string;
  changed: () => void;
  picked: Picked | null;
  pick: (p: Picked | null) => void;
}) {
  const { res, project, picked } = props;
  const row = (r: ServiceRun) => (
    <ServiceRow
      key={`${r.task?.id ?? ""}/${r.service}`}
      run={r}
      project={project}
      changed={props.changed}
      picked={same(picked, r)}
      pick={() => props.pick(same(picked, r) ? null : { task: r.task?.id ?? "", service: r.service })}
    />
  );
  const groups = groupRuns(res.runs);
  return (
    <>
      {groups.length === 0 && res.declared.some((d) => !d.shared) && (
        <p class="muted">No task has a server up. A task's page starts its services.</p>
      )}
      {groups.map((g) => (
        <div key={g.task?.id} class="group" data-group={g.task?.id}>
          <h3>{g.task && <TaskLink task={g.task} project={project} />}</h3>
          <ul class="card service-list">{g.rows.map(row)}</ul>
        </div>
      ))}
      {res.shared.length > 0 && (
        <div class="group" data-group="shared">
          <h3>Shared</h3>
          <ul class="card service-list">{res.shared.map(row)}</ul>
        </div>
      )}
      {res.outside.length > 0 && (
        <div class="group" data-group="outside">
          <h3>Started outside</h3>
          <ul class="card service-list">
            {res.outside.map((o) => (
              <OutsideRow key={`${o.pid}:${o.port}`} server={o} project={project} />
            ))}
          </ul>
        </div>
      )}
      {res.notes.map((n) => (
        <p key={n} class="muted small">
          {n}
        </p>
      ))}
    </>
  );
}

// a server started outside raises no event, so the page also reads on a timer
const POLL_MS = 5000;

export function ServersView(props: { project: string }) {
  const [project, pick] = usePickedProject(props.project);
  const [picked, setPicked] = useState<Picked | null>(null);
  const got = servers.value;
  const res = got && got.project === project ? got.res : null;
  const error = got && got.project === project ? got.error : "";

  useEffect(() => {
    if (!project.trim()) return;
    void refreshServers(project);
    const t = setInterval(() => {
      if (document.visibilityState === "visible") void refreshServers(project);
    }, POLL_MS);
    let first = true;
    const stop = serversChanged.subscribe(() => {
      if (!first) void refreshServers(project);
      first = false;
    });
    return () => {
      clearInterval(t);
      stop();
    };
  }, [project]);

  // kept for the next visit only once it read as a project
  useEffect(() => {
    if (res && project.trim()) setProject(project);
  }, [res !== null, project]);

  return (
    <Section title="Servers" aside={<a href={href("/day", { p: project })}>Today →</a>}>
      {!bound.value && (
        <div class="card form">
          <ProjectPicker
            projects={projects.value}
            value={project}
            onChange={(v) => {
              setPicked(null);
              pick(v);
            }}
          />
        </div>
      )}
      {!project.trim() && <p class="muted">Pick a project to see its servers.</p>}
      {error && <p class="error">{error}</p>}
      {!res && !error && project.trim() && <p class="muted">Loading…</p>}
      {res && res.declared.length === 0 && res.runs.length === 0 && res.shared.length === 0 && (
        <p class="muted">This project declares no service. Its project.md takes a `services` key.</p>
      )}
      {res && (
        <div class={`servers ${picked ? "with-log" : ""}`}>
          <div class="servers-list">
            <ServersBody
              res={res}
              project={project}
              changed={() => void refreshServers(project)}
              picked={picked}
              pick={setPicked}
            />
          </div>
          {picked && <LogPane project={project} picked={picked} />}
        </div>
      )}
    </Section>
  );
}

/**
 * CardServices is a task's services on its own page: the same rows and
 * actions as the Servers page, and a link there for the logs.
 */
export function CardServices(props: {
  runs: ServiceRun[];
  outside: OutsideServer[];
  project: string;
  changed: () => void;
}) {
  if (props.runs.length === 0 && props.outside.length === 0) return null;
  return (
    <Section title="Servers" aside={<a href={href("/servers", { p: props.project })}>Logs →</a>}>
      <ul class="card service-list">
        {props.runs.map((r) => (
          <ServiceRow key={`${r.task?.id ?? ""}/${r.service}`} run={r} project={props.project} changed={props.changed} />
        ))}
        {props.outside.map((o) => (
          <OutsideRow key={`${o.pid}:${o.port}`} server={o} project={props.project} />
        ))}
      </ul>
    </Section>
  );
}

/** ServerChips are a task's running servers in one line, for a card with little room. */
export function ServerChips({ task }: { task: string }) {
  const res = servers.value?.res;
  if (!res || !task) return null;
  const mine = res.runs.filter((r) => (r.task?.id ?? "").toLowerCase() === task.toLowerCase() && up(r));
  const outside = res.outside.filter((o) => (o.task?.id ?? "").toLowerCase() === task.toLowerCase());
  if (mine.length === 0 && outside.length === 0) return null;
  return (
    <p class="small server-chips" data-servers={task}>
      {mine.map((r) => (
        <span key={r.service} class={`tag ${stateClass(r)}`}>
          {r.service} {r.url ? <Address url={r.url} /> : stateWord(r)}
        </span>
      ))}
      {outside.map((o) => (
        <span key={`${o.pid}:${o.port}`} class="tag">
          outside f10 <Address url={o.url} />
        </span>
      ))}
    </p>
  );
}
