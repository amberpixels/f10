import { timestampDate } from "@bufbuild/protobuf/wkt";
import { useEffect, useState } from "preact/hooks";

import {
  BoardFreshness,
  BoardView,
  type Board as BoardMsg,
  type FeedRow,
  type Source,
  type Window,
} from "../../../gen/f10/v1/board_pb";
import { message } from "../api";
import { addsToName, ago, startOfToday } from "../format";
import { Button } from "../kit/Button";
import { EmptyState } from "../kit/EmptyState";
import { Notice } from "../kit/Notice";
import { Segmented } from "../kit/Segmented";
import { Skeleton } from "../kit/Skeleton";
import { mayExplain, Started, useExplain } from "../records/start";
import "../records/records.css";
import { PageFrame } from "../shell/PageFrame";
import { api, everyone, nameOf, rememberRequests, rememberTitles, setEveryone, taskTitle } from "../store";
import { PlainName, prNumber, RowLinks, TaskLink } from "../task/links";
import { cap } from "../task/progress";
import "../task/row.css";
import "./changes.css";
import "./home.css";

type GetBoard = (req: {
  project: string;
  view: BoardView;
  freshness?: BoardFreshness;
}) => Promise<{ board?: BoardMsg; saved?: boolean }>;

/** loadBoard shows the saved board at once, then the full read in its
 * place. A project with nothing saved answers the first call with a full
 * read, which stands. A failed refresh throws with the saved board still
 * shown. */
export async function loadBoard(
  get: GetBoard,
  project: string,
  view: BoardView,
  show: (board: BoardMsg | null, refreshing: boolean) => void,
): Promise<void> {
  const first = await get({ project, view, freshness: BoardFreshness.SAVED });
  if (!first.saved) return show(first.board ?? null, false);
  show(first.board ?? null, true);
  show((await get({ project, view })).board ?? null, false);
}

/** The board's third source is the project's checkout on this machine. */
const SOURCE_NAME: Record<string, string> = { local: "checkout" };

/** staleLine says a failed source still shows what it read earlier, and for one over the network, how it is read again. */
export function staleLine(s: Source): string {
  const now = s.stale && s.readAt ? ` Showing what it said ${ago(s.readAt)}.` : "";
  return `The ${SOURCE_NAME[s.name] ?? s.name} was not read: ${s.error.replace(/\.$/, "")}.${now}${s.name === "local" ? "" : " Reload the page to read it again."}`;
}

/** The kinds of change that are not their group's own word. */
const KINDS: Record<string, string> = { "new-tasks": "New" };

/** kindOf is a change's group in a word. */
export const kindOf = (group: string) => KINDS[group] ?? cap(group);

/** spanLine says what days the changes are of. The board falls back to the last working day while today has none. */
export function spanLine(project: string, w: Window | undefined, now = new Date()): string {
  const what = `What happened in ${nameOf(project)}`;
  if (!w?.since) return `${what}.`;
  const since = timestampDate(w.since);
  if (since >= startOfToday(now)) return `${what} today.`;
  const day = (d: Date) => new Intl.DateTimeFormat("en-GB", { weekday: "short", day: "numeric", month: "short" }).format(d).replace(",", "");
  // the end is exclusive: midnight closes the day before it
  const last = w.end ? new Date(timestampDate(w.end).getTime() - 1) : now;
  return day(last) === day(since) ? `${what} on ${day(since)}.` : `${what} since ${day(since)}.`;
}

/** explainable is the number of a request that names no task, 0 for one with a task: that one is explained from the task's page. */
const explainable = (row: FeedRow) => (!row.task?.ref && row.pr && mayExplain() ? prNumber(row.pr) : 0);

/**
 * Change is one entry. named adds whose it is, for a page that shows
 * everyone's. explains keeps the key's column where another entry has one.
 */
function Change({ row, project, named, explains }: { row: FeedRow; project: string; named: boolean; explains: boolean }) {
  const task = row.task?.ref;
  const name = task ? task.title || taskTitle(project, task.id) : "";
  const request = row.pr?.title ?? "";
  const starting = useExplain(project);
  const n = explainable(row);
  const lines = (
    <>
      <span class="f-muted">
        {named && `${row.who?.person || "Nobody named"}: `}
        {named ? row.summary : cap(row.summary)}
      </span>
      {task && request && (!name || addsToName(request, name)) && <span class="f-muted">{request}</span>}
      {n > 0 && <Started of={starting} project={project} />}
    </>
  );
  return (
    <li class="f-row f-change" data-change={row.key}>
      {task ? (
        <TaskLink task={task} project={project}>
          {lines}
        </TaskLink>
      ) : (
        <PlainName title={request || row.key}>{lines}</PlainName>
      )}
      {/* merged is the word of what was delivered, which a request another task still holds was not */}
      <span class="kind">{row.pr?.heldBy ? "Updated" : kindOf(row.group)}</span>
      <RowLinks pr={row.pr} only="pr" />
      {explains && (
        <span class="keys">
          {n > 0 && (
            <Button
              kind="quiet"
              busy={starting.busy}
              busyLabel="Starting"
              aria-label={starting.busy ? undefined : `Explain PR #${n}`}
              onClick={() => starting.start({ case: "request", value: n })}
            >
              Explain
            </Button>
          )}
        </span>
      )}
      <span class="f-when">{ago(row.at)}</span>
    </li>
  );
}

/**
 * Changes is the feed's entries: the reader's own, or everyone's with each
 * one's person. With the reader unknown there is no own to pick, so it
 * shows everyone's and says why.
 */
export function Changes({ board, project }: { board: BoardMsg; project: string }) {
  // the feed comes by group, so newest first
  const at = (r: FeedRow) => Number(r.at?.seconds ?? 0n);
  const rows = [...(board.feed?.rows ?? [])].sort((a, b) => at(b) - at(a));
  const known = board.readerKnown;
  const all = !known || everyone.value;
  const shown = all ? rows : rows.filter((r) => r.mine);
  const quiet = board.feed?.quiet?.count ?? 0;
  const more = rows.length - shown.length;

  return (
    <>
      {!known && rows.length > 0 && (
        <Notice>Everyone's changes are shown, because f10 found neither a host login nor a git email that says which are yours.</Notice>
      )}
      {rows.length === 0 && <EmptyState title="Nothing changed" />}
      {rows.length > 0 && shown.length === 0 && (
        <EmptyState title="Nothing of yours changed">
          <p>Everyone shows {rows.length}.</p>
        </EmptyState>
      )}
      {shown.length > 0 && (
        <ul class="f-tasks">
          {shown.map((r) => (
            <Change key={r.key} row={r} project={project} named={all} explains={shown.some((x) => explainable(x) > 0)} />
          ))}
        </ul>
      )}
      {shown.length > 0 && more > 0 && <p class="f-muted">Everyone shows {more} more.</p>}
      {all && quiet > 0 && <p class="f-muted">{quiet === 1 ? "1 task" : `${quiet} tasks`} had no change.</p>}
    </>
  );
}

/** Whose switches between the reader's changes and everyone's, where the board knows its reader. */
export function Whose({ board }: { board: BoardMsg | null }) {
  if (!board?.readerKnown) return null;
  return (
    <Segmented
      label="Whose changes"
      options={["Mine", "Everyone"]}
      value={everyone.value ? "Everyone" : "Mine"}
      onChange={(v) => setEveryone(v === "Everyone")}
    />
  );
}

/** Board is what changed in a project over the window. Where every task
 * stands is the home, which reads the same saved board. */
export function Board({ project }: { project: string }) {
  const [board, setBoard] = useState<BoardMsg | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [refreshing, setRefreshing] = useState(false);

  useEffect(() => {
    if (!project.trim()) return;
    let gone = false;
    setBusy(true);
    const t = setTimeout(async () => {
      try {
        await loadBoard(
          (req) => api.board.getBoard(req),
          project,
          BoardView.CHANGES,
          (b, more) => {
            if (gone) return;
            rememberRequests((b?.feed?.rows ?? []).map((r) => r.pr));
            rememberTitles(
              project,
              (b?.feed?.rows ?? []).flatMap((r) => (r.task?.ref ? [r.task.ref] : [])),
            );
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

  const failed = board?.sources.filter((s) => !s.ok && !s.skipped) ?? [];

  const age = refreshing ? ` As of ${ago(board?.generatedAt)}, reading it again.` : "";
  const lead = board ? spanLine(project, board.window) + age : !error && <Skeleton of="line" quiet />;

  return (
    <PageFrame title="Changes" lead={lead} end={<Whose board={board} />}>
      {error && <Notice tone="bad">The changes were not read: {error}</Notice>}
      {failed.map((s) => (
        <Notice key={s.name} tone="warn">
          {staleLine(s)}
        </Notice>
      ))}
      {busy && !board && <Skeleton of="tasks" ends={[76, 208, 92]} />}
      {board && <Changes board={board} project={project} />}
    </PageFrame>
  );
}
