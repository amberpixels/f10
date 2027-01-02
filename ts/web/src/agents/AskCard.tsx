import type { ComponentChildren } from "preact";
import { useState } from "preact/hooks";

import type { Ask } from "../../../gen/agents/v1/asks_pb";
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
import { choice } from "./words";

/** AskTask names the task an ask is about, or the skill a run with no task was started for, else the agent that raised it. */
export function AskTask({ ask, children }: { ask: Ask; children?: ComponentChildren }) {
  if (ask.labels.task)
    return (
      <TaskLink task={{ id: ask.labels.task }} project={askProject(ask)} opens="over">
        {children}
      </TaskLink>
    );
  const run = ask.labels.run;
  return (
    <span class="f-task">
      <b class="alone">{run === AUDIT ? <a href={hrefTo(askProject(ask), { page: "artifacts", filter: "audits" })}>Audit</a> : run ? cap(run) : ask.agent}</b>
      {children && <span class="m">{children}</span>}
    </span>
  );
}

/** optionsOf is a question's choices with the hint the agent wrote into each. The whole text is what is sent. */
export function optionsOf(all: string[]) {
  return all.map((value, i) => {
    const { label, hint } = choice(value);
    const start = i === 0 && all.length > 1 ? "Default" : "";
    return { value, label, hint: [start, hint].filter(Boolean).join(": ") || undefined };
  });
}

/** AskCard is a question an agent stopped on, its defaults picked. end is a key of the page's at the end of its head. Give it a key of askKey, never of the ask's id. */
export function AskCard({ ask, end }: { ask: Ask; end?: ComponentChildren }) {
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
      <Panel tab="An agent asks you">
        <div class="head">
          <AskTask ask={ask} />
          <span class="f-muted">
            {["Asked " + ago(ask.askedAt), batch && `batch ${batch}`].filter(Boolean).join(", ")}
          </span>
          {end}
        </div>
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
              options={optionsOf(q.options)}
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
              {many ? "Send answers" : "Answer"}
            </Button>
            <span class="f-muted">The agent goes on right after.</span>
          </div>
        )}
        {error && <Notice tone="bad">{error}</Notice>}
      </Panel>
    </form>
  );
}
