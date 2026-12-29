import type { ComponentChildren } from "preact";
import { useEffect, useMemo, useState } from "preact/hooks";

import { BoardFreshness, BoardView, type Board as BoardMsg, type Row } from "../../../gen/f10/v1/board_pb";
import type { TaskRef } from "../../../gen/f10/v1/tasks_pb";
import { message, P } from "../api";
import { blocksOf } from "../custom/dashboard";
import { problems } from "../custom/theme";
import { ago } from "../format";
import { caller, can } from "../session";
import { api, boardChanged, homeOrder, projects, rememberTitles, setProject } from "../store";
import { loadBoard, NextLine, staleLine } from "./Board";
import { PrLink, ProjectPicker, Section, SourceNotice, StaleTag, TaskLink, TaskList, type TaskLike, useFollow, usePickedProject } from "./common";
import { TaskProgress } from "../task/TaskProgress";

/** How many of the other people's rows show before the rest fold away. */
export const OTHERS_SHOWN = 12;

/** The shortest query the ledger is asked for, and how long typing must pause first. */
const FIND_MIN = 2;
const FIND_PAUSE_MS = 300;

/** matches says whether a row answers a search over its title, id, step, mover, person and request. */
export function matches(r: Row, query: string): boolean {
  const q = query.trim().toLowerCase();
  if (!q) return true;
  const p = r.progress;
  const hay = [r.key, r.task?.ref?.id, r.task?.ref?.title, r.stage, p?.step, p?.mover, p?.move, r.who?.person, r.where?.pr?.title];
  return hay.some((s) => s?.toLowerCase().includes(q));
}

/** An Entry is one line of the home: the rows that ship together, or one row shipped alone. */
export type Entry = { lead: Row; riders: Row[]; mine: boolean; done: boolean };

/** rowsOf is an entry's rows, its lead first. */
export const rowsOf = (e: Entry): Row[] => [e.lead, ...e.riders];

/** leads says whether row is the task its request's branch is named after. */
function leads(r: Row): boolean {
  const head = r.where?.pr?.head.toUpperCase() ?? "";
  const key = r.key.toUpperCase();
  return key !== "" && head.startsWith(key) && !/\d/.test(head.charAt(key.length));
}

/**
 * bundleKey is what joins a row to the rows it ships with. That is its
 * bundle's lead where the board names one, which also holds a member whose
 * own request merged into the bundle's branch. Else it is the shared request.
 */
function bundleKey(r: Row): string {
  const lead = r.in || (r.bundle ? r.key : "");
  if (lead) return `task:${lead.toUpperCase()}`;
  const n = r.where?.pr?.number ?? 0;
  return n ? `request:${n}` : "";
}

/**
 * entries joins the rows that ship together, so a bundle is one line that
 * names its tasks, in the place of its first row. The stage and the next
 * move shown are its lead's. It is the user's when any of its rows is.
 */
export function entries(rows: Row[]): Entry[] {
  const groups: Row[][] = [];
  const by = new Map<string, Row[]>();
  for (const r of rows) {
    const k = bundleKey(r);
    const group = k ? by.get(k) : undefined;
    if (group) {
      group.push(r);
      continue;
    }
    const own = [r];
    if (k) by.set(k, own);
    groups.push(own);
  }
  return groups.map((all) => {
    const lead = all.find((r) => r.bundle) ?? all.find(leads) ?? all[0];
    return { lead, riders: all.filter((r) => r !== lead), mine: all.some((r) => r.mine), done: lead.stage === "done" };
  });
}

/**
 * split is the board's entries the search keeps, in three lists that each
 * keep board order. The open ones are the user's and the others'. The
 * finished ones are one list with the user's first.
 */
export function split(rows: Row[], query: string): { mine: Entry[]; others: Entry[]; finished: Entry[] } {
  const kept = entries(rows).filter((e) => rowsOf(e).some((r) => matches(r, query)));
  const open = kept.filter((e) => !e.done);
  const done = kept.filter((e) => e.done);
  return {
    mine: open.filter((e) => e.mine),
    others: open.filter((e) => !e.mine),
    finished: [...done.filter((e) => e.mine), ...done.filter((e) => !e.mine)],
  };
}

/** orderOf is the tasks in the order the home lists them: the user's open ones, the others', then the finished. */
export function orderOf(rows: Row[]): string[] {
  const { mine, others, finished } = split(rows, "");
  return [...mine, ...others, ...finished].flatMap(rowsOf).flatMap((r) => (r.task?.ref?.id ? [r.task.ref.id] : []));
}

/** remember keeps a board's titles for the pages that hold an id alone. */
export function remember(proj: string, b: BoardMsg | null) {
  if (!b) return;
  rememberTitles(
    proj,
    b.rows.flatMap((r) => (r.task?.ref ? [r.task.ref] : [])),
    b.rows.flatMap((r) => (r.where?.pr ? [r.where.pr] : [])),
  );
}

/** taskOf is the task a row is of, by its id alone where the board gave no more, undefined for a request's row. */
function taskOf(r: Row): TaskLike | undefined {
  if (r.task?.ref) return r.task.ref;
  return r.key && !/^[#!]/.test(r.key) ? { id: r.key } : undefined;
}

/** RowCard is one line of the home: row, with the riders that share its request named beside it. */
export function RowCard({ row, riders, project }: { row: Row; riders?: Row[]; project: string }) {
  const tasks = [row, ...(riders ?? [])].flatMap((r) => taskOf(r) ?? []);
  const pr = row.where?.pr;
  const named = tasks.length > 0;
  const open = row.stage !== "done";
  return (
    <div class="card row-card">
      <div class="run-head">
        {/* each name is its own item of the row, so a long bundle wraps between names */}
        {named ? tasks.map((t) => <TaskLink key={t.id} task={t} project={project} />) : pr ? <PrLink pr={pr} project={project} /> : <strong>{row.key}</strong>}
        {/* a row an older daemon sent has no bar, and keeps its stage word */}
        {!row.progress && <span class="tag">{row.stage}</span>}
        {/* a finished row's name is the ledger's, so the tracker's age says nothing of it */}
        {named && open && <StaleTag source="tracker" />}
        {!named && pr && <StaleTag source="host" />}
        <span class="muted small">{ago(row.lastActivity)}</span>
      </div>
      {named && pr && (
        <div class="small">
          <PrLink pr={pr} project={project} />
          {pr.checks && <span class={`tag checks-${pr.checks}`}>checks {pr.checks}</span>}
          <StaleTag source="host" />
        </div>
      )}
      {/* a blocked move names what it waits on itself */}
      {row.blockedBy.length > 0 && row.progress?.mover !== "blocked" && (
        <p class="muted small">
          blocked by <TaskList tasks={row.blockedBy.map((id) => ({ id }))} project={project} />
        </p>
      )}
      <TaskProgress progress={row.progress} mine={row.mine} project={project} parts />
      {/* the progress says the move, so only a command to run is left to show */}
      {row.progress ? row.next?.command && <NextLine next={{ ...row.next, text: "" }} /> : <NextLine next={row.next} />}
    </div>
  );
}

export function Rows({ rows, project }: { rows: Entry[]; project: string }) {
  return (
    <div class="table">
      {rows.map((e) => (
        <RowCard key={e.lead.key} row={e.lead} riders={e.riders} project={project} />
      ))}
    </div>
  );
}

/**
 * HomeList is the home below its controls. The user's open rows come first,
 * then the others', then the finished ones in a fold. Last are the tasks the
 * ledger knows that the board does not hold.
 */
/** The home's blocks as built in, and every block it can draw. */
export const HOME_BLOCKS = ["mine", "others"];
export const HOME_KNOWN = ["mine", "others"];

export function HomeList(props: { board: BoardMsg; project: string; query: string; found: TaskRef[]; blocks?: string[] }) {
  const { board, project, query, found } = props;
  const blocks = props.blocks ?? HOME_BLOCKS;
  const { mine, others, finished } = split(board.rows, query);
  const onBoard = new Set(board.rows.map((r) => r.task?.ref?.id.toUpperCase()));
  const off = found.filter((t) => !onBoard.has(t.id.toUpperCase()));
  const marked = board.rows.some((r) => r.mine);
  const head = others.slice(0, OTHERS_SHOWN);
  const rest = others.slice(OTHERS_SHOWN);
  // a search shows every match: folding is for a board nobody is searching
  const fold = !query.trim() && marked && rest.length > 0;
  const parts: Record<string, ComponentChildren> = {
    mine: marked && (
      <div class="group" key="mine" data-block="mine">
        <h3>Yours</h3>
        {mine.length === 0 && <p class="muted small">{query.trim() ? "None of yours match." : "Nothing of yours is open."}</p>}
        <Rows rows={mine} project={project} />
      </div>
    ),
    others: others.length > 0 && (
      <div class="group" key="others" data-block="others">
        {marked && <h3>Everyone else's</h3>}
        <Rows rows={fold ? head : others} project={project} />
        {fold && (
          <details class="done-fold">
            <summary>{rest.length} more</summary>
            <Rows rows={rest} project={project} />
          </details>
        )}
      </div>
    ),
  };
  return (
    <>
      {board.rows.length === 0 && <p class="muted">No open tasks.</p>}
      {blocks.map((b) => parts[b])}
      {finished.length > 0 && (
        <details class="done-fold" data-block="finished" open={!!query.trim()}>
          <summary>{finished.length} finished</summary>
          <Rows rows={finished} project={project} />
        </details>
      )}
      {off.length > 0 && (
        <div class="group">
          <h3>Finished or not on the board</h3>
          <ul class="list">
            {off.map((t) => (
              <li key={t.id}>
                <TaskLink task={t} project={project} />
              </li>
            ))}
          </ul>
        </div>
      )}
      {query.trim() && mine.length + others.length + finished.length + off.length === 0 && <p class="muted">Nothing matches.</p>}
    </>
  );
}

/**
 * Home is the board's rows: the user's, everyone else's and the finished
 * ones. Embedded, it is drawn inside the Candidates page, with no title and
 * no project picker of its own.
 */
export function Home(props: { project: string; embedded?: boolean }) {
  const [project, pick] = usePickedProject(props.project);
  const [board, setBoard] = useState<BoardMsg | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [refreshing, setRefreshing] = useState(false);
  const [query, setQuery] = useState("");
  const [found, setFound] = useState<TaskRef[]>([]);
  const c = caller.value;

  useEffect(() => {
    if (!project.trim()) return;
    let gone = false;
    setBusy(true);
    setBoard(null);
    const t = setTimeout(async () => {
      try {
        await loadBoard(
          (req) => api.board.getBoard(req),
          project,
          BoardView.STATE,
          (b, more) => {
            if (gone) return;
            remember(project, b);
            // kept for the next visit only once it read as a project
            if (b) setProject(project);
            setBoard(b);
            setRefreshing(more);
            setError("");
          },
        );
      } catch (e) {
        if (!gone) setError(message(e));
      } finally {
        if (!gone) {
          setBusy(false);
          setRefreshing(false);
        }
      }
    }, 300);
    return () => {
      gone = true;
      clearTimeout(t);
    };
  }, [project]);

  useFollow(project);

  // a change the daemon recorded is already laid over the saved board, so
  // reading that again shows it, with no call to the host
  useEffect(() => {
    if (!project.trim()) return;
    let gone = false;
    const stop = boardChanged.subscribe(async () => {
      if (!boardChanged.peek()) return;
      try {
        const res = await api.board.getBoard({ project, view: BoardView.STATE, freshness: BoardFreshness.SAVED });
        if (gone || !res.board) return;
        remember(project, res.board);
        setBoard(res.board);
      } catch {
        // the board drawn stays, and the next change reads again
      }
    });
    return () => {
      gone = true;
      stop();
    };
  }, [project]);

  // the order a demo's next link follows, which is the home's own
  const order = useMemo(() => orderOf(board?.rows ?? []), [board]);
  useEffect(() => {
    if (board) homeOrder.value = { project, ids: order };
  }, [project, order]);

  useEffect(() => {
    const q = query.trim();
    if (q.length < FIND_MIN || !project.trim() || !can(c, P.findTasks)) {
      setFound([]);
      return;
    }
    let gone = false;
    const t = setTimeout(async () => {
      try {
        const res = await api.tasks.findTasks({ project, query: q });
        if (gone) return;
        rememberTitles(project, res.tasks);
        setFound(res.tasks);
      } catch {
        // the board's own matches still show
        if (!gone) setFound([]);
      }
    }, FIND_PAUSE_MS);
    return () => {
      gone = true;
      clearTimeout(t);
    };
  }, [query, project]);

  const failed = board?.sources.filter((s) => !s.ok && !s.skipped) ?? [];

  const body = (
    <>
      <div class="card form">
        {!props.embedded && <ProjectPicker projects={projects.value} value={project} onChange={pick} />}
        <label>
          Search
          <input
            type="search"
            value={query}
            onInput={(e) => setQuery((e.target as HTMLInputElement).value)}
            placeholder="a title, an id, a step or a person"
          />
        </label>
      </div>
      {!project.trim() && <p class="muted">Pick a project to see its tasks.</p>}
      {error && <p class="error">{error}</p>}
      {busy && !board && <p class="muted">Loading…</p>}
      {board && (
        <p class="muted small">
          As of {ago(board.generatedAt)}
          {refreshing && " · refreshing…"}
        </p>
      )}
      {failed.map((s) => (
        <p key={s.name} class="error small">
          {staleLine(s)}
        </p>
      ))}
      <SourceNotice />
      {c?.local &&
        !props.embedded &&
        problems(project).map((p) => (
          <p key={p} class="muted small" data-problem>
            Dashboard: {p}
          </p>
        ))}
      {board && (
        <HomeList board={board} project={project} query={query} found={found} blocks={blocksOf(project, "home", HOME_BLOCKS, HOME_KNOWN)} />
      )}
    </>
  );
  return props.embedded ? body : <Section title="Home">{body}</Section>;
}
