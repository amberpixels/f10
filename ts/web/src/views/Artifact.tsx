import { useEffect, useState } from "preact/hooks";

import { ArtifactKind } from "../../../gen/f10/v1/artifacts_pb";
import { message } from "../api";
import { reportHTML } from "../demo";
import { renderMarkdown } from "../markdown";
import { api } from "../store";
import { Section, TaskLink } from "./common";

type Shown =
  | { kind: "markdown"; html: string }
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
  return <iframe class="report" sandbox="allow-popups allow-popups-to-escape-sandbox" srcdoc={html} title={title} />;
}

export function ArtifactView(props: { root: string; task: string; kind: string; name: string }) {
  const { root, task, kind, name } = props;
  const [shown, setShown] = useState<Shown | null>(null);
  const [title, setTitle] = useState(name);
  const [error, setError] = useState("");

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
        const type = res.artifact?.contentType ?? "";
        setTitle(res.artifact?.title || name);
        const text = () => new TextDecoder().decode(res.content);
        let out: Shown;
        if (type.startsWith("text/markdown")) {
          out = { kind: "markdown", html: renderMarkdown(text()) };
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
  }, [root, task, kind, name]);

  return (
    <Section title={title} aside={<TaskLink task={{ id: task }} project={root} />}>
      {error && <p class="error">{error}</p>}
      {!shown && !error && <p class="muted">Loading…</p>}
      {shown?.kind === "markdown" && <article class="prose" dangerouslySetInnerHTML={{ __html: shown.html }} />}
      {shown?.kind === "report" && (
        <ReportFrame html={shown.html} title={title} />
      )}
      {shown?.kind === "image" && <img class="shot" src={shown.url} alt={name} />}
      {shown?.kind === "text" && <pre class="prose">{shown.text}</pre>}
    </Section>
  );
}
