import { AnswerSource, type Ask, type Question } from "../../../gen/agents/v1/asks_pb";
import { dayAndTime } from "../format";
import { Facts } from "../kit/Facts";
import "../kit/checkbox.css";
import { Notice } from "../kit/Notice";
import "../kit/optiongroup.css";
import { Tag } from "../kit/Tag";
import { LinkedText } from "../task/Document";
import "./answered.css";
import { AskTask, Background, optionsOf } from "./AskCard";
import { answeredWhere, chosen } from "./words";

/** Said is what the person typed, in the lines it was written in. */
function Said({ text }: { text: string }) {
  return (
    <blockquote class="said">
      <span class="f-small f-muted">You wrote</span>
      <p>
        <LinkedText text={text} />
      </p>
    </blockquote>
  );
}

function Asked({ q, many }: { q: Question; many: boolean }) {
  const picked = chosen(q);
  return (
    <section class="f-opts">
      <h3>
        <LinkedText text={many ? `${q.n}. ${q.text}` : q.text} />
      </h3>
      {q.options.length > 0 && (
        <ul>
          {optionsOf(q.options).map((o) => (
            <li key={o.value} class={o.value === picked ? "f-opt on" : "f-opt"}>
              <span>
                <b>{o.label}</b>
                {o.hint && <small>{o.hint}</small>}
              </span>
              {o.value === picked && (
                <Tag tone="ok" icon="check">
                  Your answer
                </Tag>
              )}
            </li>
          ))}
        </ul>
      )}
      {q.answer && !picked && <Said text={q.answer} />}
    </section>
  );
}

/** AnsweredAsk is a question that was answered, in full and with nothing to press: what was asked, what was said, and whether the agent got it. */
export function AnsweredAsk({ ask }: { ask: Ask }) {
  const stopped = ask.answeredBy === AnswerSource.CANCELLED;
  // a reply in the person's own words answers the ask as a whole
  const whole = !stopped && !ask.questions.some((q) => q.answer);
  return (
    <div class="f-answeredask">
      <AskTask ask={ask} />
      {stopped && <Notice tone="warn">Nobody answered this. It closed when its batch was stopped.</Notice>}
      <Background ask={ask} />
      {ask.questions.length === 0 && (
        <p>
          <LinkedText text={ask.text} />
        </p>
      )}
      {ask.questions.map((q) => (
        <Asked key={q.n} q={q} many={ask.questions.length > 1} />
      ))}
      {whole && ask.answer && <Said text={ask.answer} />}
      <Facts
        rows={[
          ["Asked", dayAndTime(ask.askedAt)],
          [stopped ? "Closed" : "Answered", [dayAndTime(ask.answeredAt), answeredWhere(ask)].filter(Boolean).join(", ")],
          ["Delivery", !stopped && (ask.deliveredAt ? `The agent got it, ${dayAndTime(ask.deliveredAt)}` : "Not delivered to the agent yet")],
        ]}
      />
    </div>
  );
}
