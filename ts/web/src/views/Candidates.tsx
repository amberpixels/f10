import type { ComponentChildren } from "preact";
import { useEffect, useRef, useState } from "preact/hooks";

import { BoardView } from "../../../gen/f10/v1/board_pb";
import type { DayCandidate, GetCandidatesResponse } from "../../../gen/f10/v1/day_pb";
import type { TaskRef } from "../../../gen/f10/v1/tasks_pb";
import { message, P, refusal, type Refusal } from "../api";
import { problems } from "../custom/theme";
import { backWord } from "../day";
import { ago } from "../format";
import { sizeOf, sizeWords } from "../now/order";
import { addToNow } from "../now/read";
import { Button } from "../kit/Button";
import { Checkbox } from "../kit/Checkbox";
import { EmptyState } from "../kit/EmptyState";
import { Fold } from "../kit/Fold";
import { Menu } from "../kit/Menu";
import { Notice } from "../kit/Notice";
import { SearchField } from "../kit/SearchField";
import { Segmented } from "../kit/Segmented";
import { Skeleton } from "../kit/Skeleton";
import { Tag } from "../kit/Tag";
import { caller, can } from "../session";
import { useFind } from "../shell/keys";
import { PageFrame } from "../shell/PageFrame";
import { useSelected } from "../shell/panels";
import { api, boardChanged, dayChanged, hrefTo, rememberRequests, rememberTitles } from "../store";
import { RowLinks, TaskLink } from "../task/links";
import { GuessNote, MoveLine } from "../task/Mover";
import { cap, stepText } from "../task/progress";
import "../task/row.css";
import "../task/tasklist.css";
import "./candidates.css";
import { SourceNotice } from "./common";
import { Home } from "./Home";
import { type Filter, FILTERS, filtered, groupsOf, idOf, keep, type Kept, outside, reasonOf, stale, started, withKept, wordsFor } from "./pool";

/** How long typing must pause before the pool is asked for a search. */
const SEARCH_PAUSE_MS = 300;

/**
 * What a person can do with candidates. One the token may not do is left
 * out, and its keys with it. atFoot is set for a call from the page's foot,
 * which then says itself what was refused: the row may be out of sight.
 */
export type CandidateActions = {
  /** add puts the tasks into Now. */
  add?: (tasks: string[], atFoot?: boolean) => void;
  /** hide marks the tasks as not candidates, and with hidden false brings them back. */
  hide?: (tasks: string[], hidden: boolean, atFoot?: boolean) => void;
};

/** What the foot says of an action, with the tasks its "Bring back" is for. */
type Said = { text: string; back?: string[] };

/** What the lists show of the actions: what is ticked, what runs, what was refused. All ids are in upper case. */
export type RowState = {
  ticked: Set<string>;
  tick: (id: string, on: boolean) => void;
  /** Added from this page, so the row stays and says so. */
  added: Set<string>;
  /** The tasks an action runs for, empty when none does. */
  busy: string[];
  refused: Map<string, Refusal>;
};

const IDLE: RowState = { ticked: new Set(), tick: () => {}, added: new Set(), busy: [], refused: new Map() };

function Refused({ why, children }: { why: Refusal; children?: ComponentChildren }) {
  return (
    <Notice tone="bad" fix={why.fix}>
      {children}
      {why.reason}
    </Notice>
  );
}

/** InNow stands where Add was, and takes its focus. */
function InNow() {
  return (
    <span class="in" tabIndex={-1}>
      <Tag tone="ok" icon="check">
        In Now
      </Tag>
    </span>
  );
}

/** Second is a candidate's lines under its title: how far it is and whose move, then why it is there. */
function Second({ c, project }: { c: DayCandidate; project: string }) {
  const p = started(c) ? c.progress : undefined;
  const reason = reasonOf(c);
  const related = c.why?.related;
  return (
    <>
      {p && (
        <span class="f-stepmove">
          <span class="f-muted">{stepText(p).replace("?", "")}</span>
          {(p.mover || p.move) && (
            <>
              <span class="f-muted">. </span>
              <MoveLine progress={p} project={project} />
            </>
          )}
        </span>
      )}
      <GuessNote progress={p} />
      {reason && (
        <span class="f-muted" data-why>
          {cap(reason)}
          {related && (
            <>
              {" "}
              <TaskLink task={related} project={project} inline />
            </>
          )}
        </span>
      )}
      {c.size && <span class="f-muted">{sizeWords(sizeOf(c))}</span>}
      {c.putOff && (
        <span class="f-muted" data-why>
          Put off {ago(c.putOffAt)}
          {c.backOn && `, back on ${backWord(c)}`}
          {c.reason && `: ${c.reason}`}
        </span>
      )}
      {c.removed && (
        <span class="f-muted" data-why>
          Sent back{c.reason && `: ${c.reason}`}
        </span>
      )}
    </>
  );
}

/** CandidateRow is one task of the pool: what it is, why it is there, and what to do with it. */
export function CandidateRow(props: { c: DayCandidate; project: string; actions?: CandidateActions; state?: RowState }) {
  const { c, project, actions = {}, state = IDLE } = props;
  const task = c.task;
  if (!task) return null;
  const id = idOf(c);
  const { add, hide } = actions;
  const added = state.added.has(id);
  const running = state.busy.includes(id);
  // another row's action is waited for, and this row's own keeps the focus on its button
  const wait = state.busy.length > 0 && !running;
  const refused = state.refused.get(id);
  const free = !added && !c.hidden;
  return (
    <li class="f-row f-candidate" data-task={task.id}>
      {(add || hide) && (
        <span class="pick">
          {free && <Checkbox label={`Select ${task.id}`} hideLabel checked={state.ticked.has(id)} disabled={wait || running} onChange={(on) => state.tick(id, on)} />}
        </span>
      )}
      <TaskLink task={task} project={project}>
        <Second c={c} project={project} />
      </TaskLink>
      <span class="priority">{cap(c.priority)}</span>
      <RowLinks pr={c.pr} task={task} />
      {(add || hide) && (
        <span class="keys">
          <span class="act">
            {added && <InNow />}
            {free && add && (
              <Button busy={running} busyLabel="Add" disabled={wait} aria-label={`Add ${task.id} to Now`} onClick={() => add([task.id])}>
                Add
              </Button>
            )}
            {free && hide && (
              <Menu label={`More for ${task.id}`} items={[{ label: "Not a candidate", disabled: wait || running, onSelect: () => hide([task.id], true) }]} />
            )}
            {c.hidden && hide && (
              <Button busy={running} busyLabel="Bring back" disabled={wait} aria-label={`Bring back ${task.id}`} onClick={() => hide([task.id], false)}>
                Bring back
              </Button>
            )}
          </span>
        </span>
      )}
      {refused && (
        <div class="under">
          <Refused why={refused} />
        </div>
      )}
    </li>
  );
}

/** CandidateGroups is the rows in groups, what was put off first. */
export function CandidateGroups(props: { rows: DayCandidate[]; project: string; actions?: CandidateActions; state?: RowState }) {
  return (
    <div class="f-groups" data-block="candidates">
      {groupsOf(props.rows).map((g) => (
        <section key={g.name} class="f-group" aria-label={g.name}>
          <h3>
            {g.name} <span class="n">{g.rows.length}</span>
          </h3>
          <ul class="f-tasks">
            {g.rows.map((c) => (
              <CandidateRow key={idOf(c)} c={c} project={props.project} actions={props.actions} state={props.state} />
            ))}
          </ul>
        </section>
      ))}
    </div>
  );
}

/** Outside is the tasks a tracker search found that the pool does not hold. */
function Outside(props: { tasks: TaskRef[]; project: string; add?: CandidateActions["add"]; state: RowState }) {
  const { tasks, project, add, state } = props;
  if (tasks.length === 0) return null;
  return (
    <section class="f-group" data-block="outside" aria-label="Outside the pool">
      <h3>
        Outside the pool <span class="n">{tasks.length}</span>
      </h3>
      <ul class="f-tasks">
        {tasks.map((t) => {
          const id = t.id.toUpperCase();
          const running = state.busy.includes(id);
          const refused = state.refused.get(id);
          const added = state.added.has(id);
          return (
            <li key={t.id} class="f-row" data-task={t.id}>
              <TaskLink task={t} project={project} />
              <RowLinks task={t} />
              {add && (
                <span class="keys">
                  <span class="act">
                    {added ? (
                      <InNow />
                    ) : (
                      <Button busy={running} busyLabel="Add" disabled={state.busy.length > 0 && !running} aria-label={`Add ${t.id} to Now`} onClick={() => add([t.id])}>
                        Add
                      </Button>
                    )}
                  </span>
                </span>
              )}
              {refused && (
                <div class="under">
                  <Refused why={refused} />
                </div>
              )}
            </li>
          );
        })}
      </ul>
    </section>
  );
}

/** Nothing says why no row is drawn. */
function Nothing({ query, filter }: { query: string; filter: Filter }) {
  if (query.trim())
    return (
      <EmptyState title="No candidate matches">
        <p>The search looks at the id, the title, the status, the priority and the reason.</p>
      </EmptyState>
    );
  if (filter !== "all")
    return (
      <EmptyState title="No candidate here">
        <p>All shows the whole pool.</p>
      </EmptyState>
    );
  return (
    <EmptyState title="No candidates">
      <p>Tasks in the project's backlog status show here.</p>
    </EmptyState>
  );
}

/** An Answer is the pool as read for a search, with what a filter's own words found past its limit. */
type Answer = { query: string; filter: Filter; res: GetCandidatesResponse; extra: DayCandidate[] };

const tasksWord = (ids: string[]) => (ids.length === 1 ? ids[0] : `${ids.length} tasks`);

/**
 * CandidatesView is the page of tasks that could join Now. It reads
 * the pool from saved data, and reads it again when Now, the board or a
 * mark changes. The whole board sits in a fold at its end, and is read only
 * once that is opened.
 */
export function CandidatesView({ project }: { project: string }) {
  const [answer, setAnswer] = useState<Answer | null>(null);
  const [error, setError] = useState("");
  const [said, setSaid] = useState<Said | null>(null);
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<Filter>("all");
  const [found, setFound] = useState<TaskRef[]>([]);
  const [asking, setAsking] = useState(false);
  const [board, setBoard] = useState(false);
  const [refreshing, setRefreshing] = useState(false);
  const [kept, setKept] = useState<Kept[]>([]);
  const [ticked, setTicked] = useState<Set<string>>(new Set());
  const [busy, setBusy] = useState<string[]>([]);
  const [refused, setRefused] = useState<Map<string, Refusal>>(new Map());
  // tasks added from outside the pool, which stay in their own list
  const [joined, setJoined] = useState<Set<string>>(new Set());
  // whether the last action came from the foot, which then says itself what was refused
  const [byFoot, setByFoot] = useState(false);
  const c = caller.value;
  // the project whose tracker this page already asked for, so it asks once
  const refreshed = useRef("");
  const now = useRef({ query, filter });
  now.current = { query, filter };
  const reads = useRef(0);
  const working = useRef(false);
  const page = useRef<HTMLDivElement>(null);
  /** Where the focus goes once the control that had it is gone: the row itself, or the rows after it and before it. */
  const next = useRef<{ row?: string; near?: string[] } | null>(null);
  const search = useRef<HTMLInputElement>(null);
  useFind(() => search.current);

  /** read asks for the pool as it is searched and filtered now. An answer a newer read overtook is dropped. */
  const read = async () => {
    const mine = ++reads.current;
    const { query, filter } = now.current;
    const ask = (q: string) => api.day.getCandidates({ project, query: q });
    try {
      const res = await ask(query);
      const extra = mine === reads.current ? (await Promise.all(wordsFor(filter, query, res.more).map(ask))).flatMap((r) => r.candidates) : [];
      if (mine !== reads.current) return;
      const all = [...res.candidates, ...res.hidden, ...extra];
      rememberRequests(all.map((x) => x.pr));
      rememberTitles(
        project,
        all.flatMap((x) => (x.task ? [x.task] : [])),
      );
      const listed = new Set(all.map(idOf));
      // back in the pool, so it was taken out of Now since
      setKept((k) => k.filter((x) => !listed.has(idOf(x.c))));
      // only the whole pool can say that a ticked task is gone from it
      if (!query.trim() && res.more === 0) {
        const open = new Set(res.candidates.map(idOf));
        setTicked((t) => new Set([...t].filter((id) => open.has(id))));
      }
      setAnswer({ query, filter, res, extra });
      setError("");
      return res;
    } catch (e) {
      if (mine === reads.current) setError(`The candidates were not read: ${message(e)}`);
    }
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
      await read();
    } catch (e) {
      setError(`The tracker was not read: ${message(e)}`);
    } finally {
      setRefreshing(false);
    }
  };

  useEffect(() => {
    if (!project.trim()) return;
    let gone = false;
    const load = async () => {
      const res = await read();
      // a pool saved long ago, or by a version that kept none, is read anew once
      if (gone || !res || refreshed.current === project || !stale(res)) return;
      refreshed.current = project;
      void refresh();
    };
    // a search waits for the typing to pause, and the pool itself is read at once
    let t: ReturnType<typeof setTimeout> | undefined;
    if (query.trim()) {
      t = setTimeout(load, SEARCH_PAUSE_MS);
    } else {
      setFound([]);
      void load();
    }
    // a signal calls its subscriber once on subscribing, which is no change
    const onChange = () => {
      let first = true;
      return () => {
        // the read at an action's end shows what its events tell of
        if (!first && !working.current) void load();
        first = false;
      };
    };
    const stops = [dayChanged.subscribe(onChange()), boardChanged.subscribe(onChange())];
    return () => {
      gone = true;
      clearTimeout(t);
      for (const stop of stops) stop();
    };
  }, [project, query, filter]);

  useEffect(
    () => () => {
      reads.current = -1;
    },
    [],
  );

  // an action takes the button it was started from off the page, and the focus with it
  useEffect(() => {
    const to = next.current;
    if (!to || busy.length > 0) return;
    next.current = null;
    const held = document.activeElement;
    if (held && held !== document.body) return;
    // not a row in the fold below, which is closed and takes no focus
    const drawn = [...(page.current?.querySelectorAll<HTMLElement>('[data-block="candidates"] [data-task], [data-block="outside"] [data-task]') ?? [])];
    const row = (id: string) => drawn.find((r) => r.dataset.task?.toUpperCase() === id);
    const inRow = to.row && row(to.row)?.querySelector<HTMLElement>(".in, .act button");
    const nearby = to.near?.map((id) => row(id)?.querySelector<HTMLElement>(".pick input, .act button")).find((el) => el);
    (inRow || nearby || search.current)?.focus();
  }, [busy, answer]);

  const res = answer?.res;
  const pool = res ? filtered(filter, res.candidates, answer.filter === filter ? answer.extra : []) : [];
  const rows = withKept(pool, kept);
  const added = new Set(kept.map((k) => idOf(k.c)).filter((id) => !pool.some((r) => idOf(r) === id)));
  const picked = rows.filter((r) => ticked.has(idOf(r)) && !r.hidden && !added.has(idOf(r)));
  const names = (tasks: DayCandidate[]) => tasks.flatMap((t) => (t.task ? [t.task.id] : []));
  useSelected(names(picked));

  /**
   * send makes one call per task, one after another, so that they join
   * Now in the order shown and one refusal stops none of the others. The
   * pool is read once, at the end.
   */
  const send = async (tasks: string[], call: (task: string) => Promise<unknown>, end: (done: string[], left: string[]) => Said | null, o: { stays?: boolean; atFoot?: boolean }) => {
    if (working.current) return;
    working.current = true;
    setByFoot(!!o.atFoot);
    const ids = tasks.map((t) => t.toUpperCase());
    const order = rows.map(idOf);
    const at = order.indexOf(ids[0]);
    setBusy(ids);
    setSaid(null);
    setRefused(new Map());
    const done: string[] = [];
    const no = new Map<string, Refusal>();
    for (const task of tasks) {
      try {
        await call(task);
        done.push(task);
      } catch (e) {
        no.set(task.toUpperCase(), refusal(e));
      }
    }
    working.current = false;
    setSaid(end(done, tasks.filter((t) => !done.includes(t))));
    if (done.length > 0) {
      const gone = new Set(done.map((t) => t.toUpperCase()));
      if (o.stays) {
        setKept((k) => keep(k, rows, done));
        setJoined((j) => new Set([...j, ...[...gone].filter((id) => !order.includes(id))]));
      }
      setTicked((t) => new Set([...t].filter((id) => !gone.has(id))));
      await read();
    }
    setRefused(no);
    next.current = { row: ids[0], near: at < 0 ? [] : [...order.slice(at + 1), ...order.slice(0, at).reverse()].filter((id) => !ids.includes(id)) };
    setBusy([]);
  };

  const actions: CandidateActions = {
    add: can(c, P.editNow)
      ? (tasks, atFoot) =>
          void send(
            tasks,
            (task) => addToNow(project, task),
            (done) => (done.length === 0 ? null : { text: `${tasksWord(done)} ${done.length > 1 ? "are" : "is"} in Now.` }),
            { stays: true, atFoot },
          )
      : undefined,
    hide: can(c, P.markCandidate)
      ? (tasks, hidden, atFoot) =>
          void send(
            tasks,
            (task) => api.day.markCandidate({ project, task, hidden }),
            (done, left) => {
              const one = done.length === 1;
              // kept with its key, so that what was refused can be tried again
              if (!hidden && atFoot && left.length > 0) return { text: `${tasksWord(left)} ${left.length > 1 ? "are" : "is"} still marked.`, back: left };
              if (done.length === 0) return null;
              if (!hidden) return { text: `${tasksWord(done)} ${one ? "is a candidate" : "are candidates"} again.` };
              return {
                text: one
                  ? `${done[0]} is not a candidate. It comes back when its priority or status changes.`
                  : `${done.length} tasks are not candidates. Each comes back when its priority or status changes.`,
                back: done,
              };
            },
            { atFoot },
          )
      : undefined,
  };

  const state: RowState = {
    ticked,
    tick: (id, on) =>
      setTicked((t) => {
        const to = new Set(t);
        if (on) to.add(id);
        else to.delete(id);
        return to;
      }),
    added,
    busy,
    refused: byFoot ? IDLE.refused : refused,
  };

  /** look changes what is searched or filtered, which starts the list anew: what was added is not drawn again. */
  const look = (to: { query?: string; filter?: Filter }) => {
    if (to.query !== undefined) setQuery(to.query);
    if (to.filter !== undefined) setFilter(to.filter);
    setKept([]);
    setJoined(new Set());
    setRefused(new Map());
  };

  /** tracker asks the tracker's own search, for a task this machine has never seen. */
  const tracker = async () => {
    const q = query.trim();
    if (!q || asking || !can(c, P.findTasks)) return;
    setAsking(true);
    try {
      const got = await api.tasks.findTasks({ project, query: q, tracker: true });
      rememberTitles(project, got.tasks);
      if (now.current.query.trim()) setFound(got.tasks);
      setJoined(new Set());
      setError("");
    } catch (e) {
      setError(`The tracker was not searched: ${message(e)}`);
    } finally {
      setAsking(false);
    }
  };

  const inBulk = busy.length > 0 && picked.length > 0 && busy.every((id) => ticked.has(id));

  return (
    <div ref={page}>
      <PageFrame
        title="Candidates"
        lead={
          <>
            Tasks that could join <a href={hrefTo(project, { page: "now" })}>Now</a>: what you put off, then the rest, closest to done first.
          </>
        }
      >
        <div class="f-candidates-find">
          <form
            onSubmit={(e) => {
              e.preventDefault();
              void tracker();
            }}
          >
            <SearchField label="Search by title or id" value={query} onInput={(q) => look({ query: q })} inputRef={search} />
            {query.trim() && can(c, P.findTasks) && (
              <Button type="submit" busy={asking} busyLabel="Asking the tracker">
                Search the tracker too
              </Button>
            )}
          </form>
          <Segmented label="Filter" options={FILTERS} value={filter} onChange={(f) => look({ filter: f as Filter })} />
        </div>
        {error && <Notice tone="bad">{error}</Notice>}
        <SourceNotice />
        {c?.local &&
          problems(project).map((p) => (
            <div key={p} data-problem>
              <Notice tone="warn">f10 web: {p}</Notice>
            </div>
          ))}
        {res?.notes.map((n) => (
          <div key={n} data-note>
            <Notice>{n}</Notice>
          </div>
        ))}
        {!res && !error && <Skeleton of="tasks" head ends={[64, 250, 136]} />}
        {res && (
          <>
            {rows.length > 0 ? <CandidateGroups rows={rows} project={project} actions={actions} state={state} /> : <Nothing query={answer.query} filter={filter} />}
            {filter === "all" && res.more > 0 && <p class="f-muted">and {res.more} more: search to find them</p>}
          </>
        )}
        <Outside tasks={outside(found, res ?? null).filter((t) => !added.has(t.id.toUpperCase()))} project={project} add={actions.add} state={{ ...state, added: joined }} />
        {(picked.length > 0 || said || (byFoot && refused.size > 0)) && (
          <div class="f-candidates-foot">
            {byFoot &&
              [...refused].map(([id, why]) => (
                <Refused key={id} why={why}>
                  {id}:{" "}
                </Refused>
              ))}
            {said && (
              <div data-said>
                <Notice
                  tone={byFoot && refused.size > 0 && said.back ? undefined : "ok"}
                  action={
                    said.back ? (
                      <Button kind="quiet" disabled={busy.length > 0} onClick={() => actions.hide?.(said.back!, false, true)}>
                        Bring back
                      </Button>
                    ) : (
                      <a href={hrefTo(project, { page: "now" })}>Open Now</a>
                    )
                  }
                >
                  {said.text}
                </Notice>
              </div>
            )}
            {picked.length > 0 && (
              <div data-picked>
                <Notice
                  action={
                    <>
                      {actions.hide && (
                        <Button kind="quiet" disabled={busy.length > 0} onClick={() => actions.hide!(names(picked), true, true)}>
                          Not candidates
                        </Button>
                      )}
                      {actions.add && (
                        <Button kind="primary" busy={inBulk} busyLabel="Working" disabled={busy.length > 0 && !inBulk} onClick={() => actions.add!(names(picked), true)}>
                          Add to Now
                        </Button>
                      )}
                    </>
                  }
                >
                  {picked.length} selected
                </Notice>
              </div>
            )}
          </div>
        )}
        {res && (
          <p class="f-muted">
            {res.readAt ? `The tracker was read ${ago(res.readAt)}.` : "The tracker was not read yet."}{" "}
            {can(c, P.board) && (
              <Button kind="quiet" busy={refreshing} busyLabel="Reading the tracker" onClick={() => void refresh()}>
                Read the tracker again
              </Button>
            )}
          </p>
        )}
        {res && !answer.query.trim() && res.hidden.length > 0 && (
          <div data-block="hidden">
            <Fold summary={`${res.hidden.length} not candidates`}>
              <ul class="f-tasks">
                {res.hidden.map((h) => (
                  <CandidateRow key={idOf(h)} c={h} project={project} actions={actions} state={state} />
                ))}
              </ul>
            </Fold>
          </div>
        )}
        {can(c, P.board) && (
          <div data-block="board">
            <Fold summary="Everything on the board" onToggle={setBoard}>
              {board && <Home project={project} />}
            </Fold>
          </div>
        )}
      </PageFrame>
    </div>
  );
}
