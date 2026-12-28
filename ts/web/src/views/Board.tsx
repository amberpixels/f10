import { useEffect, useState } from "preact/hooks";

import { timestampDate } from "@bufbuild/protobuf/wkt";

import {
  BoardFreshness,
  BoardView,
  type Board as BoardMsg,
  type Next,
  type Source,
} from "../../../gen/f10/v1/board_pb";
import { message } from "../api";
import { ago } from "../format";
import { api, projects } from "../store";
import { ProjectPicker, Section } from "./common";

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

/** FRESH_MS is how new a saved board must be to stand as the full read: a
 * project with nothing saved answers a saved read with a full one. */
const FRESH_MS = 15_000;

type GetBoard = (req: { project: string; view: BoardView; freshness?: BoardFreshness }) => Promise<{ board?: BoardMsg }>;

/** loadBoard shows the saved state board at once, then the full read in
 * its place. A failed refresh throws with the saved board still shown. The
 * changes view is never saved, so it is read once. */
export async function loadBoard(
  get: GetBoard,
  project: string,
  view: BoardView,
  show: (board: BoardMsg | null, refreshing: boolean) => void,
  now = () => Date.now(),
): Promise<void> {
  if (view === BoardView.STATE) {
    const saved = (await get({ project, view, freshness: BoardFreshness.SAVED })).board ?? null;
    const at = saved?.generatedAt ? timestampDate(saved.generatedAt).getTime() : 0;
    if (now() - at < FRESH_MS) return show(saved, false);
    show(saved, true);
  }
  show((await get({ project, view })).board ?? null, false);
}

/** staleLine says a failed source still shows what it read earlier. */
export function staleLine(s: Source): string {
  return `${s.name} failed: ${s.error}` + (s.stale && s.readAt ? ` · showing what it read ${ago(s.readAt)}` : "");
}

export function Board(props: { project: string }) {
  const [project, setProject] = useState(props.project || projects.value[0]?.id || "");
  const [view, setView] = useState(BoardView.STATE);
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
          view,
          (b, more) => {
            if (gone) return;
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
  }, [project, view]);

  const failed = board?.sources.filter((s) => !s.ok && !s.skipped) ?? [];

  return (
    <Section
      title="Board"
      aside={
        <div class="toggle">
          <button class={view === BoardView.STATE ? "on" : ""} onClick={() => setView(BoardView.STATE)}>
            State
          </button>
          <button class={view === BoardView.CHANGES ? "on" : ""} onClick={() => setView(BoardView.CHANGES)}>
            Changes
          </button>
        </div>
      }
    >
      <div class="card form">
        <ProjectPicker projects={projects.value} value={project} onChange={setProject} />
      </div>
      {error && <p class="error">{error}</p>}
      {busy && !board && <p class="muted">Loading…</p>}
      {board && view === BoardView.STATE && (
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
      {board && view === BoardView.STATE && (
        <div class="table">
          {board.rows.length === 0 && <p class="muted">No open tasks.</p>}
          {board.rows.map((r) => (
            <div key={r.key} class="card row-card">
              <div class="run-head">
                <strong>{r.task?.ref?.id}</strong>
                <span class="tag">{r.stage}</span>
                <span class="muted small">{ago(r.lastActivity)}</span>
              </div>
              <div class="run-title">{r.task?.ref?.title}</div>
              {r.where?.pr && (
                <a href={r.where.pr.url} target="_blank" rel="noopener noreferrer">
                  #{r.where.pr.number} {r.where.pr.checks && `· checks ${r.where.pr.checks}`}
                </a>
              )}
              {r.blockedBy.length > 0 && <p class="muted small">blocked by {r.blockedBy.join(", ")}</p>}
              <NextLine next={r.next} />
            </div>
          ))}
        </div>
      )}
      {board && view === BoardView.CHANGES && (
        <div class="table">
          {(board.feed?.rows.length ?? 0) === 0 && <p class="muted">Nothing changed in this window.</p>}
          {board.feed?.rows.map((r) => (
            <div key={r.key} class="card row-card">
              <div class="run-head">
                <strong>{r.task?.ref?.id ?? (r.pr ? `#${r.pr.number}` : r.key)}</strong>
                <span class="tag">{r.group}</span>
                <span class="muted small">{ago(r.at)}</span>
              </div>
              <div class="run-title">{r.task?.ref?.title ?? r.pr?.title}</div>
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
