import { useEffect, useState } from "preact/hooks";

import { ArtifactKind, type TaskCard } from "../../../gen/f10/v1/artifacts_pb";
import { BoardFreshness, BoardView } from "../../../gen/f10/v1/board_pb";
import { message, P } from "../api";
import { reportHTML } from "../demo";
import { projectLabel } from "../format";
import { href } from "../router";
import { caller, can } from "../session";
import { api, homeOrder, nextTask, rememberTitles } from "../store";
import { ReportFrame } from "./Artifact";
import { orderOf, remember } from "./Home";
import { Section, TaskLink, TaskName } from "./common";

const REPORT = "report.html";

/** nextHref is where the next link leads: the next task's demo when it has one, else its card. */
export function nextHref(project: string, next: TaskCard | null, id: string): string {
  return next?.demo ? href("/demo", { p: project, t: id }) : href("/task", { p: project, t: id });
}

/** DemoView is a task's demo report inside the client, between its task and the next one. */
export function DemoView(props: { root: string; task: string }) {
  const { root, task } = props;
  const [card, setCard] = useState<TaskCard | null>(null);
  const [html, setHtml] = useState("");
  const [error, setError] = useState("");
  const [loaded, setLoaded] = useState(false);
  const [next, setNext] = useState<TaskCard | null>(null);
  const nextId = nextTask(root, task);
  const c = caller.value;

  // a reload or a direct open has no home behind it: the saved board gives the order
  useEffect(() => {
    if (projectLabel(homeOrder.value.project) === projectLabel(root) && homeOrder.value.ids.length > 0) return;
    if (!root || !can(c, P.board)) return;
    let gone = false;
    api.board
      .getBoard({ project: root, view: BoardView.STATE, freshness: BoardFreshness.SAVED })
      .then((res) => {
        if (gone || !res.board) return;
        remember(root, res.board);
        homeOrder.value = { project: root, ids: orderOf(res.board.rows) };
      })
      .catch(() => {
        // the page still shows the report and the way back
      });
    return () => {
      gone = true;
    };
  }, [root]);

  useEffect(() => {
    let gone = false;
    setLoaded(false);
    setHtml("");
    setCard(null);
    (async () => {
      try {
        const got = (await api.artifacts.getTaskCard({ project: root, task })).card ?? null;
        if (gone) return;
        if (got?.task) rememberTitles(root, [got.task]);
        setCard(got);
        if (got?.demo?.report) {
          const read = async (name: string) => {
            const res = await api.artifacts.getArtifact({ project: root, task, kind: ArtifactKind.DEMO, name });
            return { content: res.content, type: res.artifact?.contentType ?? "" };
          };
          const page = await read(REPORT);
          const out = await reportHTML(new TextDecoder().decode(page.content), REPORT, read);
          if (!gone) setHtml(out);
        }
        setError("");
      } catch (e) {
        if (!gone) setError(message(e));
      } finally {
        if (!gone) setLoaded(true);
      }
    })();
    return () => {
      gone = true;
    };
  }, [root, task]);

  useEffect(() => {
    let gone = false;
    setNext(null);
    if (!nextId) return;
    api.artifacts
      .getTaskCard({ project: root, task: nextId })
      .then((res) => {
        if (gone) return;
        if (res.card?.task) rememberTitles(root, [res.card.task]);
        setNext(res.card ?? null);
      })
      .catch(() => {
        // the link still leads to the card
      });
    return () => {
      gone = true;
    };
  }, [root, nextId]);

  const ref = card?.task ?? { id: task };
  const published = card?.demo?.url;
  return (
    <Section title="Demo report">
      <nav class="between">
        <span>
          Back to <TaskLink task={ref} project={root} />
        </span>
        {nextId && (
          <a class="ref-link" href={nextHref(root, next, nextId)}>
            Next: <TaskName task={next?.task ?? { id: nextId }} project={root} />
          </a>
        )}
      </nav>
      {error && <p class="error">{error}</p>}
      {!loaded && !error && <p class="muted">Loading…</p>}
      {html && <ReportFrame html={html} title={`Demo report of ${ref.id}`} />}
      {published && (
        <p>
          <a href={published} target="_blank" rel="noopener noreferrer">
            {html ? "The published copy" : "Open the published demo report"}
          </a>
          {!html && <span class="muted small"> · it was published with no local copy, so it opens on its own site</span>}
        </p>
      )}
      {loaded && !error && !html && !published && <p class="muted">This task has no demo report.</p>}
    </Section>
  );
}
