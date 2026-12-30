import { useEffect, useState } from "preact/hooks";

import { ArtifactKind } from "../../../gen/f10/v1/artifacts_pb";
import { message, P } from "../api";
import { reportHTML } from "../demo";
import { Notice } from "../kit/Notice";
import { Skeleton } from "../kit/Skeleton";
import { ExplainKey } from "../records/start";
import "../records/records.css";
import { caller, can } from "../session";
import { DocHead } from "../shell/DocHead";
import { useSurface } from "../shell/surface";
import { api, rememberTitles, taskTitle } from "../store";
import { Document } from "../task/Document";
import { TaskLink } from "../task/links";
import "../task/taskheader.css";

type Shown =
  | { kind: "markdown"; text: string }
  | { kind: "report"; html: string }
  | { kind: "image"; url: string }
  | { kind: "text"; text: string };

export function kindOf(word: string): ArtifactKind {
  const k = ArtifactKind[word.toUpperCase() as keyof typeof ArtifactKind];
  return typeof k === "number" ? k : ArtifactKind.UNSPECIFIED;
}

/** ReportFrame shows a demo report with no scripts and no same-origin
 * access: the report is a document to read, apart from the page around it. */
export function ReportFrame({ html, title }: { html: string; title: string }) {
  return <iframe class="f-report" sandbox="allow-popups allow-popups-to-escape-sandbox" srcdoc={html} title={title} />;
}

/** useTaskTitle learns the name of a task whose page was not opened first, for the link back to it. */
function useTaskTitle(root: string, task: string) {
  useEffect(() => {
    if (taskTitle(root, task) || !can(caller.value, P.card)) return;
    api.artifacts
      .getTaskCard({ project: root, task })
      .then((res) => res.card?.task && rememberTitles(root, [res.card.task]))
      // the link still goes there, by the id alone
      .catch(() => {});
  }, []);
}

/** ArtifactView is one of a task's files. Another file starts it afresh, so none is shown under the name of the next. */
export function ArtifactView(props: { root: string; task: string; kind: string; name: string }) {
  return <FilePage key={[props.root, props.task, props.kind, props.name].join("\n")} {...props} />;
}

function FilePage({ root, task, kind, name }: { root: string; task: string; kind: string; name: string }) {
  const [shown, setShown] = useState<Shown | null>(null);
  const [title, setTitle] = useState(name);
  const [error, setError] = useState("");
  useTaskTitle(root, task);
  const { over } = useSurface();

  useEffect(() => {
    const urls: string[] = [];
    let gone = false;
    const blob = (bytes: Uint8Array, type: string) => {
      const url = URL.createObjectURL(new Blob([bytes as BlobPart], { type }));
      urls.push(url);
      return url;
    };

    (async () => {
      try {
        const res = await api.artifacts.getArtifact({ project: root, task, kind: kindOf(kind), name });
        if (gone) return;
        const type = res.artifact?.contentType ?? "";
        setTitle(res.artifact?.title || name);
        const text = () => new TextDecoder().decode(res.content);
        let out: Shown;
        if (type.startsWith("text/markdown")) {
          out = { kind: "markdown", text: text() };
        } else if (type.startsWith("text/html")) {
          const html = await reportHTML(text(), name, async (n) => {
            const img = await api.artifacts.getArtifact({ project: root, task, kind: kindOf(kind), name: n });
            return { content: img.content, type: img.artifact?.contentType ?? "" };
          });
          out = { kind: "report", html };
        } else if (type.startsWith("image/")) {
          out = { kind: "image", url: blob(res.content, type) };
        } else {
          out = { kind: "text", text: text() };
        }
        if (!gone) setShown(out);
      } catch (e) {
        if (!gone) setError(message(e));
      }
    })();

    return () => {
      gone = true;
      urls.forEach((u) => URL.revokeObjectURL(u));
    };
  }, []);

  return (
    <article class="f-doc-page">
      <DocHead title={title}>
        {/* on a page it is the way back, and in the panel one more thing to look at */}
        <TaskLink task={{ id: task }} project={root} opens={over ? "over" : "page"} />
      </DocHead>
      {(shown?.kind === "markdown" || shown?.kind === "text") && (
        <div class="f-explain-key">
          <ExplainKey project={root} subject={{ case: "file", value: { task, kind: kindOf(kind), name } }} />
        </div>
      )}
      {error && <Notice tone="bad">The file was not read: {error}</Notice>}
      {!shown && !error && <Skeleton of="text" rows={12} />}
      {shown?.kind === "markdown" && <Document text={shown.text} />}
      {shown?.kind === "report" && <ReportFrame html={shown.html} title={title} />}
      {shown?.kind === "image" && <img src={shown.url} alt={name} />}
      {shown?.kind === "text" && <Document text={shown.text} plain />}
    </article>
  );
}
