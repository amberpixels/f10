import { timestampMs } from "@bufbuild/protobuf/wkt";
import { useEffect, useState } from "preact/hooks";

import type { BrowsedArtifact } from "../../../gen/f10/v1/artifacts_pb";
import { firstPicture } from "../demo";
import { ago } from "../format";
import { api, hrefTo } from "../store";
import "./democards.css";

const REPORT = "report.html";
const LATEST = 4;

/** The pictures this tab has read, by the demo and when it was written. */
const pictures = new Map<string, Promise<string>>();

/** pictureOf is the first picture of a demo's report, "" for none. It is read as the report's page reads it. */
function pictureOf(project: string, { key, written }: BrowsedArtifact): Promise<string> {
  if (!key || key.name !== REPORT) return Promise.resolve("");
  const id = [project, key.keptAs, written && timestampMs(written)].join("\n");
  const read = async (name: string) => api.artifacts.getArtifact({ project, task: key.keptAs, kindName: key.kindName, name });
  const got =
    pictures.get(id) ??
    (async () => {
      const at = firstPicture(new TextDecoder().decode((await read(REPORT)).content));
      if (!at?.name) return at?.url ?? "";
      const { artifact, content } = await read(at.name);
      const type = artifact?.contentType ?? "";
      return type.startsWith("image/") ? URL.createObjectURL(new Blob([content as BlobPart], { type })) : "";
    })().catch(() => {
      // asked again the next time the page is opened
      pictures.delete(id);
      return "";
    });
  pictures.set(id, got);
  return got;
}

function DemoCard({ demo, project }: { demo: BrowsedArtifact; project: string }) {
  const [src, setSrc] = useState("");
  const at = demo.written && timestampMs(demo.written);
  useEffect(() => {
    let gone = false;
    void pictureOf(project, demo).then((url) => !gone && setSrc(url));
    return () => {
      gone = true;
    };
  }, [at]);
  const keptAs = demo.key?.keptAs ?? "";
  return (
    <li>
      <a href={hrefTo(project, { page: "demo", task: keptAs })}>
        <span class="picture">{src && <img src={src} alt="" onError={() => setSrc("")} />}</span>
        <b>{demo.title || keptAs}</b>
        <span class="f-small f-muted">
          {demo.task && demo.title && <span class="f-id">{demo.task.id}</span>} {ago(demo.written)}
        </span>
      </a>
    </li>
  );
}

/** DemoCards is the newest demos as pictures. read counts the reads of the list under them, and each reads these again. */
export function DemoCards({ project, read }: { project: string; read: number }) {
  const [demos, setDemos] = useState<BrowsedArtifact[]>([]);
  useEffect(() => {
    // after the list, which it must not hold up
    if (!read) return;
    let gone = false;
    api.artifacts
      .browseArtifacts({ project, filter: "demo", limit: LATEST })
      .then((res) => !gone && setDemos(res.artifacts))
      // the list under them has the demos too, and says what is wrong
      .catch(() => {});
    return () => {
      gone = true;
    };
  }, [read]);
  if (!demos.length) return null;
  return (
    <section class="f-demos" aria-labelledby="latest-demos">
      <header>
        <h2 id="latest-demos">Latest demos</h2>
        <a href={hrefTo(project, { page: "artifacts", filter: "demos" })}>All demos</a>
      </header>
      <ul>
        {demos.map((d) => (
          <DemoCard key={d.key?.keptAs} demo={d} project={project} />
        ))}
      </ul>
    </section>
  );
}
