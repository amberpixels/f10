import type { Record } from "../../../gen/f10/v1/records_pb";
import { Icon } from "../kit/Icon";
import { hrefTo } from "../store";
import "../kit/tone.css";
import { LinkedText } from "../task/Document";
import "../task/rows.css";
import { datesOf, titleOf } from "./words";

/** ExplainLinks is the saved explains about one task, newest first. The page they stand on has its id. */
export function ExplainLinks({ records, project }: { records: Record[]; project: string }) {
  const dates = datesOf(records);
  return (
    <ul class="f-rows">
      {records.map((r) => {
        return (
          <li key={r.name}>
            <Icon name="file" size={16} class="f-muted" />
            <div class="grow">
              <a href={hrefTo(project, { page: "explain", name: r.name })}>
                <b>{titleOf(r)}</b>
              </a>
              {r.asked && (
                <p class="f-muted">
                  Asked: <LinkedText text={r.asked} />
                </p>
              )}
              {r.note && <p class="f-muted">{r.note}</p>}
            </div>
            <span class="f-small f-muted">{dates.get(r.name)}</span>
          </li>
        );
      })}
    </ul>
  );
}
