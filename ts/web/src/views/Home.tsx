import type { ComponentChildren } from "preact";
import { useEffect, useMemo, useState } from "preact/hooks";

import { BoardFreshness, BoardView, type Board as BoardMsg, type Row } from "../../../gen/f10/v1/board_pb";
import type { TaskRef } from "../../../gen/f10/v1/tasks_pb";
import { message, P } from "../api";
import { blocksOf, useShownProject } from "../custom/dashboard";
import { problems } from "../custom/theme";
import { ago } from "../format";
import { caller, can } from "../session";
import { api, boardChanged, homeOrder, projects, rememberTitles, setProject } from "../store";
import { loadBoard, NextLine, staleLine } from "./Board";
import { PrLink, ProjectPicker, Section, SourceNotice, StaleTag, TaskLink, TaskList, useFollow, usePickedProject } from "./common";
import { ProjectRuns } from "./Status";

/** How many of the other people's rows show before the rest fold away. */
export const OTHERS_SHOWN = 12;

/** The shortest query the ledger is asked for, and how long typing must pause first. */
const FIND_MIN = 2;
const FIND_PAUSE_MS = 300;

/** matches says whether a row answers a search over its title, id, stage, person and request. */
export function matches(r: Row, query: string): boolean {
  const q = query.trim().toLowerCase();
  if (!q) return true;
  const hay = [r.key, r.task?.ref?.id, r.task?.ref?.title, r.stage, r.who?.person, r.where?.pr?.title];
  return hay.some((s) => s?.toLowerCase().includes(q));
}

/** split is the board's rows the search keeps, the user's own apart from the rest, each in board order. */
export function split(rows: Row[], query: string): { mine: Row[]; others: Row[] } {
  const kept = rows.filter((r) => matches(r, query));
  return { mine: kept.filter((r) => r.mine), others: kept.filter((r) => !r.mine) };
}

/** orderOf is the tasks in the order the home lists them: the user's own, then the others'. */
export function orderOf(rows: Row[]): string[] {
  const { mine, others } = split(rows, "");
  return [...mine, ...others].flatMap((r) => (r.task?.ref?.id ? [r.task.ref.id] : []));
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

export function RowCard({ row, project }: { row: Row; project: string }) {
  const ref = row.task?.ref;
  const pr = row.where?.pr;
  return (
    <div class="card row-card">
      <div class="run-head">
        {ref ? <TaskLink task={ref} project={project} /> : pr ? <PrLink pr={pr} project={project} /> : <strong>{row.key}</strong>}
        <span class="tag">{row.stage}</span>
        {ref && <StaleTag source="tracker" />}
        {!ref && pr && <StaleTag source="host" />}
        <span class="muted small">{ago(row.lastActivity)}</span>
      </div>
      {ref && pr && (
        <div class="small">
          <PrLink pr={pr} project={project} />
          {pr.checks && <span class={`tag checks-${pr.checks}`}>checks {pr.checks}</span>}
          <StaleTag source="host" />
        </div>
      )}
      {row.blockedBy.length > 0 && (
        <p class="muted small">
          blocked by <TaskList tasks={row.blockedBy.map((id) => ({ id }))} project={project} />
        </p>
      )}
      <NextLine next={row.next} />
    </div>
  );
}

export function Rows({ rows, project }: { rows: Row[]; project: string }) {
  return (
    <div class="table">
      {rows.map((r) => (
        <RowCard key={r.key} row={r} project={project} />
      ))}
    </div>
  );
}

/** HomeList is the home below its controls: the user's rows, then the
 * others', then the tasks the ledger knows that the board does not hold. */
/** The home's blocks as built in, and every block it can draw. */
export const HOME_BLOCKS = ["mine", "others"];
export const HOME_KNOWN = ["mine", "others", "runs"];

export function HomeList(props: { board: BoardMsg; project: string; query: string; found: TaskRef[]; blocks?: string[] }) {
  const { board, project, query, found } = props;
  const blocks = props.blocks ?? HOME_BLOCKS;
  const { mine, others } = split(board.rows, query);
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
    runs: <ProjectRuns key="runs" project={project} />,
  };
  return (
    <>
      {board.rows.length === 0 && <p class="muted">No open tasks.</p>}
      {blocks.map((b) => parts[b])}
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
      {query.trim() && mine.length + others.length + off.length === 0 && <p class="muted">Nothing matches.</p>}
    </>
  );
}

export function Home(props: { project: string }) {
  const [project, pick] = usePickedProject(props.project);
  useShownProject(project);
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

  // the order a demo's next link follows: the user's rows, then the others'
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

  return (
    <Section title="Home">
      <div class="card form">
        <ProjectPicker projects={projects.value} value={project} onChange={pick} />
        <label>
          Search
          <input
            type="search"
            value={query}
            onInput={(e) => setQuery((e.target as HTMLInputElement).value)}
            placeholder="a title, an id, a stage or a person"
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
        problems(project).map((p) => (
          <p key={p} class="muted small" data-problem>
            Dashboard: {p}
          </p>
        ))}
      {board && (
        <HomeList board={board} project={project} query={query} found={found} blocks={blocksOf(project, "home", HOME_BLOCKS, HOME_KNOWN)} />
      )}
    </Section>
  );
}
