import type { ExplainRun } from "../../../gen/f10/v1/explains_pb";
import { ago } from "../format";
import { Icon } from "../kit/Icon";
import "../kit/tone.css";
import { LinkedText } from "../task/Document";
import "../task/rows.css";
import { endWords, isRunning, since } from "./runs";
import { runHref } from "./start";

/** RunRows is the explains that have no record yet: what runs, and what failed. */
export function RunRows({ runs, project }: { runs: ExplainRun[]; project: string }) {
  if (runs.length === 0) return null;
  return (
    <ul class="f-rows" aria-label="Running and failed explains">
      {runs.map((r) => (
        <li key={r.id} data-run={r.id}>
          {isRunning(r) ? <Icon name="run" class="f-agent f-spin" /> : <Icon name="cross" class="f-bad" />}
          <div class="grow">
            <a href={runHref(project, r.id)}>
              <b>{r.subject}</b>
            </a>
            {r.asked && (
              <p class="f-muted">
                Asked: <LinkedText text={r.asked} />
              </p>
            )}
            {!isRunning(r) && <p class="f-muted">{endWords(r)}.</p>}
          </div>
          <span class="f-small f-muted">{isRunning(r) ? `Running ${since(r)}` : `Failed ${ago(r.ended)}`}</span>
        </li>
      ))}
    </ul>
  );
}
