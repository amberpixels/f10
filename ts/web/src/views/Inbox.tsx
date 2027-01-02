import { AnsweredRows } from "../agents/AnsweredRows";
import { AskCards } from "../agents/AskCards";
import { EmptyState } from "../kit/EmptyState";
import { Notice } from "../kit/Notice";
import { Skeleton } from "../kit/Skeleton";
import { PageHead } from "../shell/PageHead";
import { answeredAsks, askProject, asksError, openAsks, ours, ourAsks } from "../store";
import "./inbox.css";

function line(n: number): string {
  return n === 1 ? "1 agent stopped and waits for your answer." : `${n} agents stopped and wait for your answer.`;
}

/** Inbox is the asks that wait in this tab's project, and what was answered since midnight. */
export function Inbox() {
  const open = ourAsks(openAsks.value);
  const answered = [...(ourAsks(answeredAsks.value) ?? [])].reverse();
  return (
    <div class="f-inbox">
      <PageHead title="Notifications" line={open?.length ? line(open.length) : undefined} />
      {asksError.value && <Notice tone="bad">The questions were not read: {asksError.value}</Notice>}
      {open === null && !asksError.value && <Skeleton of="panel" />}
      <AskCards of={(a) => ours(askProject(a))} />
      {open?.length === 0 && <EmptyState title="No agent waits for you">An agent's question shows here once it stops on one.</EmptyState>}
      {answered.length > 0 && (
        <section class="f-answered">
          <h2>Answered today</h2>
          <AnsweredRows asks={answered} named />
        </section>
      )}
    </div>
  );
}
