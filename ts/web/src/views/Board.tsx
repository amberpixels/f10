import { useEffect, useState } from "preact/hooks";

import {
  BoardFreshness,
  BoardView,
  type Board as BoardMsg,
  type Next,
  type Source,
} from "../../../gen/f10/v1/board_pb";
import { message } from "../api";
import { ago } from "../format";
import { api, bound, projects, rememberTitles, setProject } from "../store";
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
      {board && (
        <div class="table">
          {(board.feed?.rows.length ?? 0) === 0 && <p class="muted">Nothing changed in this window.</p>}
          {board.feed?.rows.map((r) => (
            <div key={r.key} class="card row-card">
              <div class="run-head">
                {r.task?.ref ? (
                  <TaskLink task={r.task.ref} project={project} />
                ) : r.pr ? (
                  <PrLink pr={r.pr} project={project} />
                ) : (
                  <strong>{r.key}</strong>
                )}
                <span class="tag">{r.group}</span>
                <span class="muted small">{ago(r.at)}</span>
              </div>
              {r.task?.ref && r.pr && (
                <div class="small">
                  <PrLink pr={r.pr} project={project} />
                </div>
              )}
              {r.summary && <p class="small">{r.summary}</p>}
            </div>
          ))}
          {board.feed?.quiet && board.feed.quiet.count > 0 && (
            <p class="muted small">{board.feed.quiet.count} tasks had no change.</p>
          )}
        </div>
      )}
    </Section>
  );
}
