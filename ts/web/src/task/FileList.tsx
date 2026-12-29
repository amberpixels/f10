import { type Artifact, ArtifactKind, type TaskCard } from "../../../gen/f10/v1/artifacts_pb";
import { when } from "../format";
import { Fold } from "../kit/Fold";
import { Icon } from "../kit/Icon";
import "../kit/tone.css";
import { roundsOf } from "./Findings";
import { ExternalLink } from "./links";
import { cap } from "./progress";
import "./rows.css";

/** A FileRow is one file by its kind, with what it says or when it was written. */
export type FileRow = { file: Artifact; name: string; note: string };

/** filesOf is a card's files: the newest of each kind, then the older ones. */
export function filesOf(card: TaskCard): { now: FileRow[]; before: FileRow[] } {
  const now: FileRow[] = [];
  const before: FileRow[] = [];
  const add = (to: FileRow[], file: Artifact | undefined, name: string, note = "") => file && to.push({ file, name, note: note || when(file.modified) });

  const [verdict, ...verdicts] = [...card.verdicts].reverse();
  const { last, before: earlier, old } = roundsOf(card.rounds);
  add(now, card.plan, "Plan");
  add(now, card.spike, "Spike report");
  add(now, verdict?.file, "Verdict", cap(verdict?.verdict ?? ""));
  add(now, last?.file, `Review round ${last?.round}`);
  add(now, card.handoff, "Handoff");
  add(now, card.demo?.report, "Demo report");
  for (const f of card.earlierPlans) add(before, f, "Earlier plan");
  for (const v of verdicts) add(before, v.file, "Verdict", cap(v.verdict));
  for (const r of [...earlier, ...old]) add(before, r.file, `Review round ${r.round}`);
  return { now, before };
}

/** FileList is the files kept for a task, named by kind. They open inside f10, all but a demo that was published. */
export function FileList(props: { card: TaskCard; href: (f: Artifact) => string }) {
  const { card, href } = props;
  const { now, before } = filesOf(card);
  const url = card.demo?.url;
  if (now.length === 0 && !url) return null;
  const rows = (list: FileRow[]) =>
    list.map((r) => (
      <li key={`${ArtifactKind[r.file.kind]}-${r.file.name}`}>
        <Icon name="file" size={16} class="f-muted" />
        <a class="grow" href={href(r.file)}>
          {r.name}
        </a>
        <span class="f-small f-muted">{r.note}</span>
      </li>
    ));
  return (
    <>
      <ul class="f-rows">
        {rows(now)}
        {url && (
          <li>
            <ExternalLink href={url} icon="file" name={card.demo?.report ? "Published demo" : "Demo report, published"} />
          </li>
        )}
      </ul>
      {before.length > 0 && (
        <Fold summary={`${before.length} earlier ${before.length === 1 ? "file" : "files"}`}>
          <ul class="f-rows">{rows(before)}</ul>
        </Fold>
      )}
    </>
  );
}
