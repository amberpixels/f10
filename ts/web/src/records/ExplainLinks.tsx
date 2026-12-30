import type { Record } from "../../../gen/f10/v1/records_pb";
import { Icon } from "../kit/Icon";
import "../kit/tone.css";
import { href } from "../router";
import "../task/rows.css";
import { whenWords } from "./words";

/** ExplainLinks is the saved explains about one task, newest first. */
export function ExplainLinks({ records, project }: { records: Record[]; project: string }) {
  return (
    <ul class="f-rows">
      {records.map((r) => (
        <li key={r.name}>
          <Icon name="file" size={16} class="f-muted" />
          <a class="grow" href={href("/explain", { p: project, n: r.name })}>
            {r.subject}
          </a>
          <span class="f-small f-muted">{whenWords(r)}</span>
        </li>
      ))}
    </ul>
  );
}
