import type { Artifact, CardFile, TaskCard } from "../../../gen/f10/v1/artifacts_pb";
import { ago } from "../format";
import { Fold } from "../kit/Fold";
import { Icon } from "../kit/Icon";
import "../kit/tone.css";
import { ExternalLink } from "./links";
import "./rows.css";

/**
 * FileList is the files kept for a task, as the card lists them, with the
 * earlier ones folded. They open inside f10, all but one with an address of its own.
 */
export function FileList(props: { card: TaskCard; href: (f: Artifact) => string | undefined }) {
  const { card, href } = props;
  const now = card.files.filter((f) => !f.earlier);
  const before = card.files.filter((f) => f.earlier);
  if (card.files.length === 0) return null;
  const row = ({ file, name, note, url }: CardFile) => (
    <li key={`${file?.kindName}-${file?.name}`}>
      {url ? (
        <ExternalLink href={url} icon="file" name={name} />
      ) : (
        <>
          <Icon name="file" size={16} class="f-muted" />
          <a class="grow" href={file && href(file)}>
            {name}
          </a>
          <span class="f-small f-muted">{note || ago(file?.modified)}</span>
        </>
      )}
    </li>
  );
  return (
    <>
      <ul class="f-rows">{now.map(row)}</ul>
      {before.length > 0 && (
        <Fold summary={`${before.length} earlier ${before.length === 1 ? "file" : "files"}`}>
          <ul class="f-rows">{before.map(row)}</ul>
        </Fold>
      )}
    </>
  );
}
