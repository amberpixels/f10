import type { ComponentChildren } from "preact";
import { useEffect, useMemo, useState } from "preact/hooks";

import { BoardFreshness, BoardView, type Board as BoardMsg, type Row } from "../../../gen/f10/v1/board_pb";
import type { TaskRef } from "../../../gen/f10/v1/tasks_pb";
import { message, P } from "../api";
import { blocksOf } from "../custom/look";
import { ago } from "../format";
import { caller, can } from "../session";
import { sizeOf, sizeWords } from "../now/order";
import { api, boardChanged, homeOrder, rememberRequests, rememberTitles } from "../store";
import { EmptyState } from "../kit/EmptyState";
import { Fold } from "../kit/Fold";
import { Notice } from "../kit/Notice";
import { matches as holds } from "../kit/options";
import { SearchField } from "../kit/SearchField";
import { Skeleton } from "../kit/Skeleton";
import { PrLink, TaskLink } from "../task/links";
import { cap, sideOf } from "../task/progress";
import { SIDES, TaskList } from "../task/TaskList";
import { type Line, rowTask, type TaskItem, TaskRow } from "../task/TaskRow";
import { loadBoard, staleLine } from "./Board";
import "./home.css";

/** How many of the other people's rows show before the rest fold away. */
export const OTHERS_SHOWN = 12;

/** The shortest query the ledger is asked for, and how long typing must pause first. */
const FIND_MIN = 2;
const FIND_PAUSE_MS = 300;

/** matches says whether a row answers a search over its title, id, step, mover, person and request. */
export function matches(r: Row, query: string): boolean {
  const q = query.trim();
  if (!q) return true;
  const p = r.progress;
  const hay = [r.key, r.task?.ref?.id, r.task?.ref?.title, r.stage, p?.step, p?.mover, p?.move, r.who?.person, r.where?.pr?.title];
  return holds(hay.filter(Boolean).join("\n"), q);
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

/** byMove is the entries by whose move their lead's is, as a TaskList groups them, in board order for each. */
function byMove(list: Entry[]): Entry[] {
  const at = (e: Entry) => SIDES.indexOf(sideOf(e.lead.progress, e.lead.mine));
  return [...list].sort((a, b) => at(a) - at(b));
}

/**
 * split is the board's entries the search keeps, in three lists. The open
 * ones are the user's and the others', each in the order it is drawn, so a
 * cut keeps the rows that wait for the user. The finished ones are one list
 * in board order with the user's first.
 */
export function split(rows: Row[], query: string): { mine: Entry[]; others: Entry[]; finished: Entry[] } {
  const kept = entries(rows).filter((e) => rowsOf(e).some((r) => matches(r, query)));
  const open = kept.filter((e) => !e.done);
  const done = kept.filter((e) => e.done);
  return {
    mine: byMove(open.filter((e) => e.mine)),
    others: byMove(open.filter((e) => !e.mine)),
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
  rememberRequests(b.rows.map((r) => r.where?.pr));
  rememberTitles(
    proj,
    b.rows.flatMap((r) => (r.task?.ref ? [r.task.ref] : [])),
  );
}

/** names is several tasks in a line, each a link. */
function names(ids: { id: string; title?: string }[], project: string): ComponentChildren {
  return ids.map((t, i) => (
    <span key={t.id}>
      {i > 0 && ", "}
      <TaskLink task={t} project={project} inline />
    </span>
  ));
}

/** linesOf is what an entry says beside its move: what ships with it, what holds it, and what a part leaves. */
function linesOf({ lead, riders }: Entry, project: string): Line[] {
  const p = lead.progress;
  const with_ = riders.flatMap((r) => rowTask(r).task ?? []);
  const out: Line[] = [];
  if (with_.length > 0) out.push({ text: <>Ships with {names(with_, project)}</> });
  if (lead.size) out.push({ text: sizeWords(sizeOf(lead)) });
  // a blocked move names what it waits on itself
  if (lead.blockedBy.length > 0 && p?.mover !== "blocked") out.push({ text: <>Blocked by {names(lead.blockedBy.map((id) => ({ id })), project)}</> });
  // a row an older daemon sent has no progress, and keeps its stage word
  if (!p && lead.stage) out.push({ text: cap(lead.stage) });
  if (p && p.parts.length > 0)
    out.push({
      text: (
        <>
          Merged before:{" "}
          {p.parts.map((part) => (
            <PrLink key={part.number} pr={{ number: part.number, url: part.url }} />
          ))}
        </>
      ),
    });
  if (p?.left && p.move !== p.left) out.push({ text: `Left: ${p.left}` });
  // the progress says the move, so only a command to run is left to show
  if (!p && lead.next?.text) out.push({ text: `Next: ${lead.next.text}` });
  else if (lead.next?.command)
    out.push({
      text: (
        <>
          Next: <code>{lead.next.command}</code>
        </>
      ),
    });
  return out;
}

type EntryItem = TaskItem & { entry: Entry };

const itemOf = (entry: Entry): EntryItem => ({ ...rowTask(entry.lead), entry });

/** When is the row's last activity, which stands where a row's action would: the board has none. */
function When({ row }: { row: Row }) {
  return <span class="f-when">{ago(row.lastActivity)}</span>;
}

function Open({ rows, project }: { rows: Entry[]; project: string }) {
  return <TaskList tasks={rows.map(itemOf)} project={project} lines={(t) => linesOf(t.entry, project)} action={(t) => <When row={t.entry.lead} />} />;
}

/** Finished is rows that owe no move, so nothing groups them. */
function Finished({ rows, project }: { rows: Entry[]; project: string }) {
  return (
    <ul class="f-tasks">
      {rows.map((e) => (
        <TaskRow key={e.lead.key} item={itemOf(e)} project={project} lines={linesOf(e, project)} action={<When row={e.lead} />} />
      ))}
    </ul>
  );
}

/** The home's blocks as built in, and every block it can draw. */
export const HOME_BLOCKS = ["mine", "others"];
export const HOME_KNOWN = ["mine", "others"];

/**
 * HomeList is the board below its search. The user's open rows come first,
 * then the others', then the finished ones in a fold. Last are the tasks the
 * ledger knows that the board does not hold.
 */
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
      <section class="f-board" key="mine" data-block="mine">
        <h2>Yours</h2>
        {mine.length === 0 && <p class="f-muted">{query.trim() ? "None of yours match." : "Nothing of yours is open."}</p>}
        <Open rows={mine} project={project} />
      </section>
    ),
    others: others.length > 0 && (
      <section class="f-board" key="others" data-block="others">
        {marked && <h2>Everyone else's</h2>}
        <Open rows={fold ? head : others} project={project} />
        {fold && (
          <Fold summary={`${rest.length} more`}>
            <Open rows={rest} project={project} />
          </Fold>
        )}
      </section>
    ),
  };
  if (query.trim() && mine.length + others.length + finished.length + off.length === 0) return <EmptyState title="Nothing matches" />;
  return (
    <>
      {board.rows.length === 0 && <EmptyState title="No open tasks" />}
      {blocks.map((b) => parts[b])}
      {finished.length > 0 && (
        <div data-block="finished">
          <Fold summary={`${finished.length} finished`} open={!!query.trim()}>
            <Finished rows={finished} project={project} />
          </Fold>
        </div>
      )}
      {off.length > 0 && (
        <section class="f-board" data-block="off">
          <h2>Finished or not on the board</h2>
          <ul class="f-tasks">
            {off.map((t) => (
              <TaskRow key={t.id} item={{ task: t }} project={project} />
            ))}
          </ul>
        </section>
      )}
    </>
  );
}

/** Home is the whole board, in the fold at the end of the Candidates page: the user's rows, everyone else's and the finished ones. */
export function Home({ project }: { project: string }) {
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

  return (
    <div class="f-home">
      <SearchField label="Search the board" placeholder="A title, an id, a step or a person" value={query} onInput={setQuery} />
      {error && <Notice tone="bad">The board was not read: {error}</Notice>}
      {busy && !board && <Skeleton of="tasks" head />}
      {failed.map((s) => (
        <Notice key={s.name} tone="warn">
          {staleLine(s)}
        </Notice>
      ))}
      {board && (
        <>
          <p class="f-muted">
            As of {ago(board.generatedAt)}
            {refreshing && ", reading it again"}
          </p>
          <HomeList board={board} project={project} query={query} found={found} blocks={blocksOf(project, "home", HOME_BLOCKS, HOME_KNOWN)} />
        </>
      )}
    </div>
  );
}
