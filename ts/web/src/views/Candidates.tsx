import { timestampDate } from "@bufbuild/protobuf/wkt";
import { useEffect, useRef, useState } from "preact/hooks";

import { BoardView } from "../../../gen/f10/v1/board_pb";

import type { DayCandidate, GetCandidatesResponse } from "../../../gen/f10/v1/day_pb";
import type { TaskRef } from "../../../gen/f10/v1/tasks_pb";
import { message, P } from "../api";
import { problems } from "../custom/theme";
import { ago } from "../format";
import { href } from "../router";
import { caller, can } from "../session";
import { api, boardChanged, dayChanged, projects, rememberTitles, setProject } from "../store";
import { TaskProgress } from "../task/TaskProgress";
import { Home } from "./Home";
import { PrLink, ProjectPicker, Section, SourceNotice, StaleTag, TaskLink, useFollow, usePickedProject } from "./common";

/** How long typing must pause before the pool is asked for a search. */
const SEARCH_PAUSE_MS = 300;

/** How old the tracker's read may be before the page asks for a new one on opening. */
export const POOL_STALE_MS = 10 * 60_000;

/** stale says the pool was never read from the tracker, or was read longer ago than POOL_STALE_MS. */
export function stale(res: GetCandidatesResponse, now = Date.now()): boolean {
  return !res.readAt || now - timestampDate(res.readAt).getTime() > POOL_STALE_MS;
}

/** What a person can do with a candidate. Each is one call. */
export type CandidateActions = {
  /** add puts the task into today's Day, as one that must be done today when must is set. */
  add: (task: string, must: boolean) => void;
  /** hide marks the task as not a candidate, and with hidden false brings it back. */
  hide: (task: string, hidden: boolean) => void;
};

/** outside is the tasks a search found that the pool does not list. */
export function outside(found: TaskRef[], res: GetCandidatesResponse | null): TaskRef[] {
  const listed = new Set([...(res?.candidates ?? []), ...(res?.hidden ?? [])].map((c) => c.task?.id.toUpperCase()));
  return found.filter((t) => !listed.has(t.id.toUpperCase()));
}

/** relationOf is how a related task is tied to open work: the words of its reason before the task's name. */
export function relationOf(text: string): string {
  return ["waits for", "subtask of", "follow-up of"].find((r) => text.startsWith(r)) ?? text;
}

/** Why is the reason a candidate is in the pool, its related task as a link. */
function Why({ c, project }: { c: DayCandidate; project: string }) {
  const why = c.why;
  if (c.removed) return <span class="tag">removed from Today{c.reason && `: ${c.reason}`}</span>;
  if (!why?.text) return null;
  const related = why.related;
  // the reason ends in the related task's name, which is drawn as its link
  const lead = relationOf(why.text);
  return (
    <span class="tag candidate-why">
      {related ? (
        <>
          {lead} <TaskLink task={related} project={project} />
        </>
      ) : (
        why.text
      )}
    </span>
  );
}

/** CandidateRow is one task of the pool: what it is, why it is there, and what to do with it. */
export function CandidateRow({ c, project, actions }: { c: DayCandidate; project: string; actions?: CandidateActions }) {
  const task = c.task;
  if (!task) return null;
  return (
    <li class="card row-card candidate" data-task={task.id}>
      <div class="run-head">
        <TaskLink task={task} project={project} />
        <Why c={c} project={project} />
        {c.priority && <span class={`tag priority-${c.priority}`}>{c.priority}</span>}
        {c.status && !c.pr && <span class="muted small">{c.status}</span>}
        <StaleTag source="tracker" />
      </div>
      {c.pr && (
        <div class="small">
          <PrLink pr={c.pr} project={project} />
          {c.pr.checks && <span class={`tag checks-${c.pr.checks}`}>checks {c.pr.checks}</span>}
        </div>
      )}
      {c.progress && <TaskProgress progress={c.progress} project={project} />}
      {actions && (
        <div class="day-controls">
          {c.hidden ? (
            <button class="link" onClick={() => actions.hide(task.id, false)}>
              Bring back
            </button>
          ) : (
            <>
              <button onClick={() => actions.add(task.id, false)}>Add to Today</button>
              <button class="link" onClick={() => actions.add(task.id, true)}>
                Must do today
              </button>
              <button class="link" onClick={() => actions.hide(task.id, true)}>
                Not a candidate
              </button>
            </>
          )}
        </div>
      )}
    </li>
  );
}

/**
 * CandidatesList is the pool below its controls: the candidates closest to
 * done first, the tasks a search found outside it, and the hidden ones in
 * a fold.
 */
export function CandidatesList(props: {
  res: GetCandidatesResponse;
  project: string;
  query: string;
  found: TaskRef[];
  actions?: CandidateActions;
}) {
  const { res, project, query, found, actions } = props;
  const off = outside(found, res);
  const searching = query.trim() !== "";
  return (
    <>
      {res.notes.map((n) => (
        <p key={n} class="muted small" data-note>
          {n}
        </p>
      ))}
      {res.candidates.length === 0 && (
        <p class="muted">{searching ? "Nothing in the pool matches." : "No candidates. Tasks in the project's backlog status show here."}</p>
      )}
      <ul class="table candidates" data-block="candidates">
        {res.candidates.map((c) => (
          <CandidateRow key={c.task?.id} c={c} project={project} actions={actions} />
        ))}
      </ul>
      {res.more > 0 && <p class="muted small">and {res.more} more: search to find them</p>}
      {off.length > 0 && (
        <div class="group" data-block="outside">
          <h3>Outside the pool</h3>
          <ul class="list">
            {off.map((t) => (
              <li key={t.id}>
                <TaskLink task={t} project={project} />
                {actions && (
                  <button class="link" onClick={() => actions.add(t.id, false)}>
                    Add to Today
                  </button>
                )}
              </li>
            ))}
          </ul>
        </div>
      )}
      {!searching && res.hidden.length > 0 && (
        <details class="done-fold" data-block="hidden">
          <summary>{res.hidden.length} not candidates</summary>
          <ul class="table candidates">
            {res.hidden.map((c) => (
              <CandidateRow key={c.task?.id} c={c} project={project} actions={actions} />
            ))}
          </ul>
        </details>
      )}
    </>
  );
}

/**
 * CandidatesView is the page of tasks that could be done today. It reads
 * the pool from saved data, and reads it again when the Day, the board or a
 * mark changes. What the home showed sits in a fold at its end, which reads
 * the board only once opened.
 */
export function CandidatesView(props: { project: string }) {
  const [project, pick] = usePickedProject(props.project);
  const [res, setRes] = useState<GetCandidatesResponse | null>(null);
  const [error, setError] = useState("");
  const [said, setSaid] = useState("");
  const [query, setQuery] = useState("");
  const [found, setFound] = useState<TaskRef[]>([]);
  const [asking, setAsking] = useState(false);
  const [board, setBoard] = useState(false);
  const [refreshing, setRefreshing] = useState(false);
  const c = caller.value;
  // the project whose tracker this page already asked for, so it asks once
  const refreshed = useRef("");
  const asked = useRef("");
  asked.current = query;

  const read = async (q: string) => {
    const got = await api.day.getCandidates({ project, query: q });
    // a slower answer to an older search must not replace a newer one
    if (asked.current !== q) return;
    rememberTitles(
      project,
      [...got.candidates, ...got.hidden].flatMap((x) => (x.task ? [x.task] : [])),
      [...got.candidates, ...got.hidden].flatMap((x) => (x.pr ? [x.pr] : [])),
    );
    setRes(got);
    setError("");
    return got;
  };

  /**
   * refresh has the daemon read the board in full, which reads the tracker's
   * backlog and saves it, then reads the pool again. The saved pool stays
   * drawn meanwhile, and a read that fails leaves it as it was.
   */
  const refresh = async () => {
    if (!can(c, P.board)) return;
    setRefreshing(true);
    try {
      await api.board.getBoard({ project, view: BoardView.STATE });
      await read(asked.current);
    } catch (e) {
      setError(message(e));
    } finally {
      setRefreshing(false);
    }
  };

  useFollow(project);

  useEffect(() => {
    if (!project.trim()) return;
    let gone = false;
    const load = () => {
      read(query)
        .then((got) => {
          // a pool saved long ago, or by a version that kept none, is read anew once
          if (gone || !got || refreshed.current === project || !stale(got)) return;
          refreshed.current = project;
          void refresh();
        })
        .catch((e) => !gone && setError(message(e)));
    };
    // a search waits for the typing to pause, and the pool itself is read at once
    let t: ReturnType<typeof setTimeout> | undefined;
    if (query.trim()) {
      t = setTimeout(load, SEARCH_PAUSE_MS);
    } else {
      setFound([]);
      load();
    }
    // a signal calls its subscriber once on subscribing, which is no change
    const onChange = () => {
      let first = true;
      return () => {
        if (!first) load();
        first = false;
      };
    };
    const stops = [dayChanged.subscribe(onChange()), boardChanged.subscribe(onChange())];
    return () => {
      gone = true;
      clearTimeout(t);
      for (const stop of stops) stop();
    };
  }, [project, query]);

  // kept for the next visit only once it read as a project
  useEffect(() => {
    if (res && project.trim()) setProject(project);
  }, [res !== null, project]);

  const done = (text: string) => {
    setSaid(text);
    return read(asked.current);
  };

  const run = (call: () => Promise<unknown>, text: string) => {
    setError("");
    call()
      .then(() => done(text))
      .catch((e) => setError(message(e)));
  };

  const actions: CandidateActions | undefined = can(c, P.editDay)
    ? {
        add: (task, must) =>
          run(
            () => api.day.editDay({ project, edit: { task, change: { case: "added", value: { task, must } } } }),
            must ? `${task} is in Today, as one that must be done.` : `${task} is in Today.`,
          ),
        hide: (task, hidden) =>
          run(
            () => api.day.markCandidate({ project, task, hidden }),
            hidden ? `${task} is not a candidate. It comes back when its priority or status changes.` : `${task} is a candidate again.`,
          ),
      }
    : undefined;

  /** tracker asks the tracker's own search, for a task this machine has never seen. */
  const tracker = async () => {
    const q = query.trim();
    if (!q || !can(c, P.findTasks)) return;
    setAsking(true);
    try {
      const got = await api.tasks.findTasks({ project, query: q, tracker: true });
      rememberTitles(project, got.tasks);
      setFound(got.tasks);
      setError("");
    } catch (e) {
      setError(message(e));
    } finally {
      setAsking(false);
    }
  };

  return (
    <Section title="Candidates" aside={<a href={href("/day", { p: project })}>Today →</a>}>
      <form
        class="card form"
        onSubmit={(e) => {
          e.preventDefault();
          void tracker();
        }}
      >
        <ProjectPicker projects={projects.value} value={project} onChange={pick} />
        <label>
          Search
          <input
            type="search"
            value={query}
            onInput={(e) => setQuery((e.target as HTMLInputElement).value)}
            placeholder="a title, an id, a status or a reason"
          />
        </label>
        {query.trim() && can(c, P.findTasks) && (
          <button type="submit" disabled={asking}>
            {asking ? "Asking the tracker…" : "Search the tracker too"}
          </button>
        )}
      </form>
      {!project.trim() && <p class="muted">Pick a project to see its candidates.</p>}
      {error && <p class="error">{error}</p>}
      {said && (
        <p class="small" data-said>
          {said} <a href={href("/day", { p: project })}>Open Today</a>
        </p>
      )}
      {!res && !error && project.trim() && <p class="muted">Loading…</p>}
      {res && (
        <p class="muted small">
          Tasks that could be done today, closest to done first.
          {res.readAt && ` The tracker was read ${ago(res.readAt)}.`}
          {refreshing && " Reading the tracker…"}
          {!refreshing && can(c, P.board) && (
            <>
              {" "}
              <button class="link" onClick={() => void refresh()}>
                Read the tracker again
              </button>
            </>
          )}
        </p>
      )}
      <SourceNotice />
      {c?.local &&
        problems(project).map((p) => (
          <p key={p} class="muted small" data-problem>
            Dashboard: {p}
          </p>
        ))}
      {res && <CandidatesList res={res} project={project} query={query} found={found} actions={actions} />}
      {project.trim() && can(c, P.board) && (
        <details class="done-fold" data-block="board" onToggle={(e) => setBoard((e.target as HTMLDetailsElement).open)}>
          <summary>Everything on the board</summary>
          {board && <Home project={project} embedded />}
        </details>
      )}
    </Section>
  );
}
