import { useState } from "preact/hooks";

import type { Ask, Question } from "../../../gen/agents/v1/asks_pb";
import { P } from "../api";
import { ago } from "../format";
import { Button } from "../kit/Button";
import { Notice } from "../kit/Notice";
import { OptionGroup } from "../kit/OptionGroup";
import { Panel } from "../kit/Panel";
import { caller, can } from "../session";
import { AUDIT } from "../skills";
import { askProject, hrefTo } from "../store";
import { LinkedText } from "../task/Document";
import { TaskLink } from "../task/links";
import { MentionField } from "../task/MentionField";
import { cap } from "../task/progress";
import "./askcard.css";
import { draftOf, sendAnswer, setAnswer } from "./drafts";

/** AskTask names the task an ask is about, or the skill a run with no task was started for, else the agent that raised it. */
export function AskTask({ ask, children }: { ask: Ask; children?: preact.ComponentChildren }) {
  if (ask.labels.task)
    return (
      <TaskLink task={{ id: ask.labels.task }} project={askProject(ask)} opens="over">
        {children}
      </TaskLink>
    );
  const run = ask.labels.run;
  return (
    <span class="f-task">
      <b class="alone">{run === AUDIT ? <a href={hrefTo(askProject(ask), { page: "audits" })}>Audit</a> : run ? cap(run) : ask.agent}</b>
      {children && <span class="m">{children}</span>}
    </span>
  );
}

/** optionsOf is a question's options with the hint of each. The whole text is what is sent, and what is drawn where no parts were kept. */
export function optionsOf({ options, choices }: Pick<Question, "options" | "choices">) {
  return options.map((value, i) => {
    const { label, hint } = choices[i] ?? { label: value, hint: "" };
    const start = i === 0 && options.length > 1 ? "Default" : "";
    return { value, label, hint: [start, hint].filter(Boolean).join(": ") || undefined };
  });
}

/** Background is what the agent told beside its questions, a line for each sentence. */
export function Background({ ask }: { ask: Ask }) {
  if (ask.context.length === 0) return null;
  return (
    <div class="f-background">
      {ask.context.map((line, i) => (
        <p key={i}>
          <LinkedText text={line} />
        </p>
      ))}
    </div>
  );
}

/** AskCard is a question an agent stopped on, its defaults picked. Give it a key of askKey, never of the ask's id. */
export function AskCard({ ask }: { ask: Ask }) {
  const canAnswer = can(caller.value, P.answerAsk);
  const { values, busy, error } = draftOf(ask);
  const [tried, setTried] = useState(false);
  // the daemon refuses an empty answer where there is no default to take
  const empty = (n: number) => !values[n]?.trim();
  const many = ask.questions.length > 1;

  // an ask raised before the label was renamed carries it as drive
  const batch = ask.labels.batch ?? ask.labels.drive;

  function submit(e: Event) {
    e.preventDefault();
    setTried(true);
    if (busy || !canAnswer || ask.questions.some((q) => q.options.length === 0 && empty(q.n))) return;
    void sendAnswer(ask);
  }

  return (
    <form class="f-ask" onSubmit={submit}>
      <Panel tab="Your answer is needed">
        <div class="head">
          <AskTask ask={ask} />
          <span class="f-muted">
            {["Asked " + ago(ask.askedAt), batch && `batch ${batch}`].filter(Boolean).join(", ")}
          </span>
        </div>
        <Background ask={ask} />
        {ask.questions.length === 0 && (
          <p>
            <LinkedText text={ask.text} />
          </p>
        )}
        {ask.questions.map((q) => {
          const text = many ? `${q.n}. ${q.text}` : q.text;
          const off = !canAnswer || busy;
          return q.options.length > 0 ? (
            <OptionGroup
              key={q.n}
              legend={<LinkedText text={text} />}
              options={optionsOf(q)}
              value={values[q.n]}
              disabled={off}
              onChange={(v) => setAnswer(ask, q.n, v)}
            />
          ) : (
            <MentionField
              key={q.n}
              project={askProject(ask)}
              label={text}
              drawn={<LinkedText text={text} />}
              multiline
              value={values[q.n]}
              disabled={off}
              error={tried && empty(q.n) ? "Write an answer. This question has no default." : undefined}
              onInput={(v) => setAnswer(ask, q.n, v)}
            />
          );
        })}
        {canAnswer && (
          <div class="foot">
            <Button kind="primary" size="large" type="submit" busy={busy} busyLabel="Sending">
              {many ? "Send answers" : "Send answer"}
            </Button>
            <span class="f-muted">The agent goes on right after.</span>
          </div>
        )}
        {error && <Notice tone="bad">{error}</Notice>}
      </Panel>
    </form>
  );
}
