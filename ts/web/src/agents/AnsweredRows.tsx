import { AnswerSource, type Ask } from "../../../gen/agents/v1/asks_pb";
import { ago } from "../format";
import { openAnswered } from "../shell/panels";
import { cap } from "../task/progress";
import "../task/row.css";
import "./answered.css";
import { askKey } from "./drafts";
import { answeredWhere, firstQuestion, said } from "./words";

/** AnsweredRows is answered questions, a row each. A row opens its question over the page. named says the task too, where a list holds several. */
export function AnsweredRows({ asks, named }: { asks: Ask[]; named?: boolean }) {
  return (
    <ul class="f-tasks f-answeredrows">
      {asks.map((a) => (
        <li key={askKey(a)} class="f-row">
          <button type="button" aria-haspopup="dialog" onClick={() => openAnswered(a)}>
            <b>{firstQuestion(a)}</b>
            <span class="f-muted said">{said(a)}</span>
            <span class="where">
              {[named && (a.labels.task || cap(a.labels.run ?? "") || a.agent), ago(a.answeredAt), answeredWhere(a)].filter(Boolean).join(", ")}
            </span>
            {!a.deliveredAt && a.answeredBy !== AnswerSource.CANCELLED && <span class="f-warn">Not delivered to the agent yet</span>}
          </button>
        </li>
      ))}
    </ul>
  );
}
