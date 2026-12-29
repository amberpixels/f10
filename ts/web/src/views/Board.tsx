import { useEffect, useState } from "preact/hooks";

import {
  BoardFreshness,
  BoardView,
  type Board as BoardMsg,
  type FeedRow,
  type Next,
  type Source,
} from "../../../gen/f10/v1/board_pb";
import { message } from "../api";
import { addsToName, ago } from "../format";
import { api, bound, everyone, projects, rememberTitles, setEveryone, setProject, taskTitle } from "../store";
import { PrLink, ProjectPicker, Section, TaskLink, usePickedProject } from "./common";

/** NextLine is a row's next move: its sentence, else the command a row
 * such as a task not started yet carries alone. */
export function NextLine({ next }: { next?: Next }) {
  if (next?.text) return <p class="muted small">Next: {next.text}</p>;
  if (next?.command)
    return (
      <p class="muted small">
        Next: <code>{next.command}</code>
      </p>
    );
  return null;
}

type GetBoard = (req: {
  project: string;
  view: BoardView;
  freshness?: BoardFreshness;
}) => Promise<{ board?: BoardMsg; saved?: boolean }>;

/** loadBoard shows the saved state board at once, then the full read in
 * its place. A project with nothing saved answers the first call with a
 * full read, which stands. A failed refresh throws with the saved board
 * still shown. The changes view is never saved, so it is read once. */
export async function loadBoard(
  get: GetBoard,
  project: string,
  view: BoardView,
  show: (board: BoardMsg | null, refreshing: boolean) => void,
): Promise<void> {
  if (view === BoardView.STATE) {
    const first = await get({ project, view, freshness: BoardFreshness.SAVED });
    if (!first.saved) return show(first.board ?? null, false);
    show(first.board ?? null, true);
  }
  show((await get({ project, view })).board ?? null, false);
}

/** staleLine says a failed source still shows what it read earlier. */
export function staleLine(s: Source): string {
  return `${s.name} failed: ${s.error}` + (s.stale && s.readAt ? ` · showing what it read ${ago(s.readAt)}` : "");
}

/** Change is one entry: what happened, the task, its request and when, and whose it is where the page shows everyone's. */
function Change({ row, project, named }: { row: FeedRow; project: string; named: boolean }) {
  const task = row.task?.ref;
  const name = task ? task.title || taskTitle(project, task.id) : "";
  return (
    <li class="change-row" data-change={row.key}>
      <span class="change-what">{row.summary || row.group}</span>
      {task && <TaskLink task={task} project={project} />}
      {row.pr && <PrLink pr={row.pr} project={project} bare={!!name && !addsToName(row.pr.title, name)} />}
      {!task && !row.pr && <strong>{row.key}</strong>}
      {named && <span class="muted small change-who">{row.who?.person || "nobody named"}</span>}
      <span class="muted small change-when">{ago(row.at)}</span>
    </li>
  );
}

/**
 * Changes is the feed's entries: the reader's own, or everyone's with each
 * one's person. With the reader unknown there is no own to pick, so it
 * shows everyone's and says why.
 */
export function Changes({ board, project }: { board: BoardMsg; project: string }) {
  // the feed comes by group, which a line does not name, so newest first
  const at = (r: FeedRow) => Number(r.at?.seconds ?? 0n);
  const rows = [...(board.feed?.rows ?? [])].sort((a, b) => at(b) - at(a));
  const known = board.readerKnown;
  const all = !known || everyone.value;
  const shown = all ? rows : rows.filter((r) => r.mine);
  const quiet = board.feed?.quiet?.count ?? 0;

  return (
    <>
      {known ? (
        <div class="toggle" role="group" aria-label="Whose changes">
          {[false, true].map((on) => (
            <button type="button" key={String(on)} class={all === on ? "on" : ""} aria-pressed={all === on} onClick={() => setEveryone(on)}>
              {on ? "Everyone" : "Mine"}
            </button>
          ))}
        </div>
      ) : (
        rows.length > 0 && (
          <p class="muted small">
            Everyone's changes are shown, because f10 found neither a host login nor a git email that says which are yours.
          </p>
        )
      )}
      {rows.length === 0 && <p class="muted">Nothing changed in this window.</p>}
      {rows.length > 0 && shown.length === 0 && (
        <p class="muted">Nothing of yours changed in this window. Everyone shows {rows.length}.</p>
      )}
      {shown.length > 0 && (
        <ul class="change-list">
          {shown.map((r) => (
            <Change key={r.key} row={r} project={project} named={all} />
          ))}
        </ul>
      )}
      {all && quiet > 0 && <p class="muted small">{quiet} tasks had no change.</p>}
    </>
  );
}

/** Board is what changed in a project over the window. Where every task
 * stands is the home, which reads the same saved board. */
export function Board(props: { project: string }) {
  const [project, pick] = usePickedProject(props.project);
  const [board, setBoard] = useState<BoardMsg | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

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
          (b) => {
            if (gone) return;
            rememberTitles(
              project,
              (b?.feed?.rows ?? []).flatMap((r) => (r.task?.ref ? [r.task.ref] : [])),
              (b?.feed?.rows ?? []).flatMap((r) => (r.pr ? [r.pr] : [])),
            );
            if (b) setProject(project);
            setBoard(b);
            setError("");
          },
        );
      } catch (e) {
        if (!gone) setError(message(e));
      } finally {
        if (!gone) setBusy(false);
      }
    }, 300);
    return () => {
      gone = true;
      clearTimeout(t);
    };
  }, [project]);

  const failed = board?.sources.filter((s) => !s.ok && !s.skipped) ?? [];

  return (
    <Section title="Changes">
      {!bound.value && (
        <div class="card form">
          <ProjectPicker projects={projects.value} value={project} onChange={pick} />
        </div>
      )}
      {error && <p class="error">{error}</p>}
      {busy && !board && <p class="muted">Loading…</p>}
      {failed.map((s) => (
        <p key={s.name} class="error small">
          {staleLine(s)}
        </p>
      ))}
      {board && <Changes board={board} project={project} />}
    </Section>
  );
}
