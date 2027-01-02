import { timestampMs } from "@bufbuild/protobuf/wkt";

import { type ArtifactNote, ArtifactTone, type BrowsedArtifact } from "../../../gen/f10/v1/artifacts_pb";
import { ago, clockTime, dayWord, startOfToday } from "../format";
import { Icon } from "../kit/Icon";
import "../kit/tone.css";
import type { Place } from "../places";
import { hrefTo } from "../store";
import { LinkedText } from "../task/Document";
import { TaskLink } from "../task/links";
import "../task/rows.css";
import "../task/tasklist.css";
import "./artifactlist.css";

const TONES: Record<ArtifactTone, string> = {
  [ArtifactTone.UNSPECIFIED]: "",
  [ArtifactTone.GOOD]: "f-ok",
  [ArtifactTone.CAREFUL]: "f-warn",
  [ArtifactTone.BAD]: "f-bad",
};

/** idOf is one file's own key, for a map or a list. */
export const idOf = (k: BrowsedArtifact["key"]) => [k?.kindName, k?.keptAs, k?.name].join("\n");

/** placeOf is where a file opens. */
function placeOf({ key }: BrowsedArtifact): Place {
  const { kindName = "", keptAs = "", name = "" } = key ?? {};
  if (kindName === "explain" || kindName === "audit") return { page: kindName, name };
  return kindName === "demo" ? { page: "demo", task: keptAs } : { page: "file", task: keptAs, kind: kindName, name };
}

/** byDay groups files by the day they were written on this device's clock. They come newest first. */
export function byDay(files: BrowsedArtifact[], now = new Date()): { day: string; files: BrowsedArtifact[] }[] {
  const today = startOfToday(now).getTime();
  const yesterday = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1).getTime();
  const out: { day: string; files: BrowsedArtifact[] }[] = [];
  for (const f of files) {
    const at = f.written ? timestampMs(f.written) : 0;
    const day = !f.written ? "No date" : at >= today ? "Today" : at >= yesterday ? "Yesterday" : dayWord(f.written, now.getTime());
    if (out.at(-1)?.day !== day) out.push({ day, files: [] });
    out.at(-1)!.files.push(f);
  }
  return out;
}

const DAY_MS = 86_400_000;
/** timeOf is a row's time: how long ago within a day, else the time of its day, which the head over it names. */
const timeOf = ({ written }: BrowsedArtifact) => (written && Date.now() - timestampMs(written) < DAY_MS ? ago(written) : clockTime(written));

function Row({ file, note, project }: { file: BrowsedArtifact; note?: ArtifactNote; project: string }) {
  const { task, label } = file;
  const title = file.title || task?.id || file.key?.keptAs || "";
  return (
    <li class="f-artifact" data-file={idOf(file.key).replaceAll("\n", " ").trim()}>
      <Icon name="file" size={16} class="f-muted" />
      <span class="kind">{label}</span>
      <span class="what">
        {/* a task has several files, so the link alone says which one it is */}
        <a href={hrefTo(project, placeOf(file))} aria-label={`${label}: ${title}`}>
          <b>{title}</b>
        </a>
        {task && title !== task.id && (
          <>
            {" "}
            <TaskLink task={task} project={project} inline idOnly />
          </>
        )}
        {file.asked && (
          <span class="asked f-muted">
            Asked: <LinkedText text={file.asked} />
          </span>
        )}
      </span>
      <span class={`note ${note ? TONES[note.tone] : ""}`}>{note?.text}</span>
      <span class="time">{timeOf(file)}</span>
    </li>
  );
}

/** ArtifactList is files by day, newest first. whole says they are all there are: else the last day may go on. */
export function ArtifactList(props: { files: BrowsedArtifact[]; noteOf: (f: BrowsedArtifact) => ArtifactNote | undefined; whole: boolean; project: string }) {
  const { files, noteOf, whole, project } = props;
  const days = byDay(files);
  return (
    <div class="f-artifacts">
      {days.map(({ day, files }, i) => (
        <section key={day} class="f-group">
          <h2>
            {day}
            {(whole || i < days.length - 1) && <span class="n">{files.length}</span>}
          </h2>
          <ul class="f-rows">
            {files.map((f) => (
              <Row key={idOf(f.key)} file={f} note={noteOf(f)} project={project} />
            ))}
          </ul>
        </section>
      ))}
    </div>
  );
}
