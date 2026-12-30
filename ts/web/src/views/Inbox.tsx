import { AnswerSource } from "../../../gen/agents/v1/asks_pb";
import { AskTask } from "../agents/AskCard";
import { AskCards } from "../agents/AskCards";
import { answeredWhere, said } from "../agents/words";
import { ago } from "../format";
import { EmptyState } from "../kit/EmptyState";
import { Notice } from "../kit/Notice";
import { Skeleton } from "../kit/Skeleton";
import { PageHead } from "../shell/PageHead";
import { answeredAsks, askProject, asksError, openAsks, ours, ourAsks } from "../store";
import "../task/row.css";
import "./inbox.css";

function line(n: number): string {
  return n === 1 ? "1 agent stopped and waits for your answer." : `${n} agents stopped and wait for your answer.`;
}

/** Inbox is the asks that wait in this tab's project, and what was answered since midnight. */
export function Inbox() {
  const open = ourAsks(openAsks.value);
  const answered = ourAsks(answeredAsks.value) ?? [];
  return (
    <div class="f-inbox">
      <PageHead title="Inbox" line={open?.length ? line(open.length) : undefined} />
      {asksError.value && <Notice tone="bad">The questions were not read: {asksError.value}</Notice>}
      {open === null && !asksError.value && <Skeleton of="panel" />}
      <AskCards of={(a) => ours(askProject(a))} />
      {open?.length === 0 && <EmptyState title="No agent waits for you">An agent's question shows here once it stops on one.</EmptyState>}
      {answered.length > 0 && (
        <section class="f-answered">
          <h2>Answered today</h2>
          <ul class="f-tasks">
            {answered.map((a) => (
              <li key={a.id} class="f-row">
                <AskTask ask={a}>
                  <span class="f-muted said">{said(a)}</span>
                  {!a.deliveredAt && a.answeredBy !== AnswerSource.CANCELLED && <span class="f-warn">Not delivered to the agent yet</span>}
                </AskTask>
                <span class="where">{[ago(a.answeredAt), answeredWhere(a)].filter(Boolean).join(", ")}</span>
              </li>
            ))}
          </ul>
        </section>
      )}
    </div>
  );
}
