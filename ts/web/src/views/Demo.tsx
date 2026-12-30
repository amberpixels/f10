import { useEffect, useState } from "preact/hooks";

import { ArtifactKind, type TaskCard } from "../../../gen/f10/v1/artifacts_pb";
import { BoardFreshness, BoardView } from "../../../gen/f10/v1/board_pb";
import { message, P } from "../api";
import { reportHTML } from "../demo";
import { projectLabel } from "../format";
import { href } from "../router";
import { caller, can } from "../session";
import { api, homeOrder, nextTask, rememberTitles, taskTitle } from "../store";
import { EmptyState } from "../kit/EmptyState";
import { Notice } from "../kit/Notice";
import { Skeleton } from "../kit/Skeleton";
import "../task/document.css";
import { ExternalLink, TaskLink } from "../task/links";
import "../task/taskheader.css";
import { ReportFrame } from "./Artifact";
import { orderOf, remember } from "./Home";

const REPORT = "report.html";

/** nextHref is where the next link leads: the next task's demo when it has one, else its card. */
export function nextHref(project: string, next: TaskCard | null, id: string): string {
  return next?.demo ? href("/demo", { p: project, t: id }) : href("/task", { p: project, t: id });
}

/** DemoView is a task's demo report inside the client, between its task and the next one. Another task's starts it afresh. */
export function DemoView(props: { root: string; task: string }) {
  return <DemoPage key={`${props.root}\n${props.task}`} {...props} />;
}

function DemoPage({ root, task }: { root: string; task: string }) {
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
  const nextTitle = next?.task?.title || taskTitle(root, nextId);
  return (
    <article class="f-doc-page">
      <header class="f-doc-head">
        <TaskLink task={ref} project={root} />
        <h1>Demo report</h1>
      </header>
      {(published || nextId) && (
        <nav class="ways" aria-label="From this report">
          {published && <ExternalLink href={published} icon="file" name={html ? "Published copy" : "Open the published demo report"} />}
          {nextId && (
            <a class="f-ref" data-ref="task" href={nextHref(root, next, nextId)}>
              Next: <span class="f-id">{nextId}</span> {nextTitle}
            </a>
          )}
        </nav>
      )}
      {error && <Notice tone="bad">The report was not read: {error}</Notice>}
      {!loaded && !error && <Skeleton of="text" rows={12} />}
      {html && <ReportFrame html={html} title={`Demo report of ${ref.id}`} />}
      {loaded && !error && !html && !published && (
        <EmptyState title="No demo report">Nobody has made one for this task yet.</EmptyState>
      )}
      {loaded && !error && !html && published && (
        <p class="f-small f-muted">It was published with no copy kept here, so it opens on its own site.</p>
      )}
    </article>
  );
}
