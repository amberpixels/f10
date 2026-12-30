import { useEffect } from "preact/hooks";

import { ExplainState } from "../../../gen/f10/v1/explains_pb";
import { Button } from "../kit/Button";
import { EmptyState } from "../kit/EmptyState";
import { Facts } from "../kit/Facts";
import { Notice } from "../kit/Notice";
import { Skeleton } from "../kit/Skeleton";
import { rename } from "../router";
import { LinkedText } from "../task/Document";
import { TaskLink } from "../task/links";
import { hrefTo } from "../store";
import { endWords, isRunning, since, useExplainRuns } from "./runs";
import { mayExplain, Started, useExplain } from "./start";
import { StopKey } from "./StopKey";
import "../task/document.css";
import "../task/taskheader.css";
import "./records.css";

/** RunPage is an explain that has no record yet. Once it has, the address becomes the record's, and the page with it. */
export function RunPage({ project, run }: { project: string; run: string }) {
  const { runs, error, again } = useExplainRuns(project, run);
  const starting = useExplain(project);
  const r = runs?.[0];
  const record = r?.state === ExplainState.DONE ? r.record : "";
  useEffect(() => {
    const to = record && hrefTo(project, { page: "explain", name: record });
    if (to) rename(to);
  }, [record]);
  return (
    <article class="f-doc-page f-record">
      <header class="f-doc-head">
        <a class="f-back" href={hrefTo(project, { page: "explains" })}>
          Back to Explains
        </a>
        <h1 tabIndex={-1}>{r?.subject || "An explain"}</h1>
      </header>
      {!r && !error && <Skeleton of="text" rows={4} />}
      {!r && error && <EmptyState title="This explain was not found">{error}</EmptyState>}
      {r && (
        <>
          <Facts
            rows={[
              ["Task", r.task && <TaskLink task={{ id: r.task }} project={project} inline />],
              ["Asked", r.asked && <LinkedText text={r.asked} />],
            ]}
          />
          {isRunning(r) && (
            <>
              <Notice action={<StopKey project={project} run={r.id} done={again} />}>Running {since(r)}.</Notice>
              <p class="f-small f-muted">It goes on when you leave this page, and shows on every device.</p>
              {error && <Notice tone="warn">Not known how it stands now: {error}</Notice>}
            </>
          )}
          {!isRunning(r) && !record && (
            <Notice
              tone={r.state === ExplainState.STOPPED ? undefined : "bad"}
              action={
                mayExplain() && (
                  <Button busy={starting.busy} busyLabel="Starting" onClick={() => starting.start({ case: "run", value: r.id })}>
                    Try again
                  </Button>
                )
              }
            >
              {endWords(r)}.
            </Notice>
          )}
          <Started of={starting} project={project} />
        </>
      )}
    </article>
  );
}
