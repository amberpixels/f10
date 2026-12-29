import type { ComponentChildren } from "preact";
import { useEffect, useRef, useState } from "preact/hooks";

import type { FollowedSource } from "../../../gen/f10/v1/events_pb";
import type { KnownProject } from "../../../gen/f10/v1/projects_pb";
import { PhaseStatus, type RunStatus } from "../../../gen/f10/v1/runs_pb";
import { ago, clockTime, phaseWord } from "../format";
import { href } from "../router";
import { bound, failing, following, prTitle, project as current, projects, sourceOf, sources, taskTitle } from "../store";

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

/** prNumber is a request's number, read off its address when it has no other. */
export function prNumber(pr: PrLike): number {
  if (pr.number) return pr.number;
  const m = /\/(?:pull|merge_requests)\/(\d+)/.exec(pr.url ?? "");
  return m ? Number(m[1]) : 0;
}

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

export function Phases({ status }: { status: RunStatus }) {
  const r = status.run;
  if (!r) return null;
  const phases: [string, PhaseStatus][] = [
    ["capture", r.capture],
    ["plan", r.plan],
    ["ship", r.ship],
  ];
  return (
    <span class="phases" aria-label="phases">
      {phases.map(([name, p]) => (
        <span key={name} class={`phase ${phaseWord(p)}`} title={`${name}: ${phaseWord(p)}`}>
          {name[0]}
        </span>
      ))}
    </span>
  );
}

/** stopped says why a run stopped and what unblocks it, empty while it runs. */
export function Stopped({ status }: { status: RunStatus }) {
  const r = status.run;
  if (!r || !(r.note || r.ask || r.wait)) return null;
  return (
    <div class="stopped">
      {r.ask && <p class="ask-line">Asks: {r.ask}</p>}
      {r.wait && <p>Waiting on {r.wait}</p>}
      {r.note && <p>{r.note}</p>}
      {r.next && <p class="muted">Next: {r.next}</p>}
    </div>
  );
}

export function Checks({ status }: { status: RunStatus }) {
  const s = status.shipment;
  if (!s?.pr) return null;
  const c = s.checks;
  return (
    <div class="checks">
      <PrLink pr={{ url: s.pr }} project={status.run?.root ?? ""} />
      {s.prState && <span class="tag">{s.prState.toLowerCase()}</span>}
      {c?.state && <span class={`tag checks-${c.state}`}>checks {c.state}</span>}
      {c?.failed.map((f) => (
        <div key={f.name} class="failed-check">
          ✕{" "}
          {f.url ? (
            <a href={f.url} target="_blank" rel="noopener noreferrer">
              {f.name}
            </a>
          ) : (
            f.name
          )}
        </div>
      ))}
    </div>
  );
}

export function ProjectPicker(props: {
  projects: KnownProject[];
  value: string;
  onChange: (v: string) => void;
}) {
  // a tab opened for one project offers no other
  if (bound.value) return null;
  return (
    <label>
      Project
      <input
        list="known-projects"
        value={props.value}
        onInput={(e) => props.onChange((e.target as HTMLInputElement).value)}
        placeholder="github.com/owner/repo"
        required
      />
      <datalist id="known-projects">
        {props.projects.map((p) => (
          <option key={p.id} value={p.id}>
            {p.name}
          </option>
        ))}
      </datalist>
    </label>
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

/**
 * usePickedProject is the project a page shows: the one its address names,
 * else the one last opened, until the picker names another. The address
 * seeds it and a new address moves it, but it never pins it, so the picker
 * works on a page opened by a link that carries a project.
 */
export function usePickedProject(fromAddress: string): [string, (v: string) => void] {
  const [picked, setPicked] = useState(fromAddress || bound.value || current.value || projects.value[0]?.id || "");
  // only a later address moves it: the first one seeded it, and running
  // for it too would undo a pick made before the effect ran
  const seen = useRef(fromAddress);
  useEffect(() => {
    if (fromAddress === seen.current) return;
    seen.current = fromAddress;
    if (fromAddress) setPicked(fromAddress);
  }, [fromAddress]);
  // the project list can arrive after the first draw
  const first = projects.value[0]?.id ?? "";
  useEffect(() => {
    if (!picked && first) setPicked(first);
  }, [first]);
  return [picked, setPicked];
}

/**
 * useFollow marks project as the one the page now up shows, for as long as
 * the page is up, so the daemon keeps its requests and tasks current.
 */
export function useFollow(project: string) {
  useEffect(() => {
    if (!project.trim()) return;
    following.value = project;
    return () => {
      if (following.value === project) following.value = "";
    };
  }, [project]);
}

/** What each source's facts are called on a card. */
const SOURCE_FACT = { host: "request", tracker: "status" } as const;

/** sourceLine says what is wrong with a failing source, and for a rate limit when reading resumes. */
export function sourceLine(s: FollowedSource, now = Date.now()): string {
  const last = s.answeredAt ? `last read ${ago(s.answeredAt, now)}` : "never read";
  if (s.limitedUntil) return `${s.name} rate limited · reading resumes at ${clockTime(s.limitedUntil)} · ${last}`;
  return `${s.name} not read: ${s.error} · ${last}`;
}

/** SourceNotice is one line per failing source of the followed project, and nothing while every source answers. */
export function SourceNotice() {
  const bad = sources.value.filter(failing);
  if (bad.length === 0) return null;
  return (
    <>
      {bad.map((s) => (
        <p key={s.name} class="error small source-notice">
          {sourceLine(s)}
        </p>
      ))}
    </>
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
