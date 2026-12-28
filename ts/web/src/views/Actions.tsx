import { useEffect, useState } from "preact/hooks";

import type { Ask } from "../../../gen/agents/v1/asks_pb";
import { CardActionKind, type CardAction, type TaskCard } from "../../../gen/f10/v1/artifacts_pb";
import type { Caller } from "../../../gen/f10/v1/daemon_pb";
import { StartMode, type FinishPreview } from "../../../gen/f10/v1/runs_pb";
import { P, refusal, type Refusal } from "../api";
import { caller, can } from "../session";
import { api, openAsks, refreshAsks, refreshRuns } from "../store";
import { PrLink, Section, TaskList } from "./common";
import { AskForm, sendAnswer } from "./Inbox";
import { startReply } from "./Start";
import { fileHref } from "./Task";

/** The call each action makes, which the caller's token must allow. An open-PR link calls nothing. */
const needs: Partial<Record<CardActionKind, string>> = {
  [CardActionKind.FINISH]: P.finish,
  [CardActionKind.START]: P.start,
  [CardActionKind.RESUME]: P.resume,
  [CardActionKind.ANSWER]: P.listAsks,
  [CardActionKind.SETTLE]: P.forward,
};

/** offered is the card's actions the caller may take. It hides controls only: the server still decides. */
export function offered(card: TaskCard, c: Caller | null): CardAction[] {
  return card.actions.filter((a) => {
    const proc = needs[a.kind];
    return a.kind === CardActionKind.OPEN_PR || (!!proc && can(c, proc));
  });
}

/** taskAsks is the open asks about task. */
export function taskAsks(asks: Ask[] | null, task: string): Ask[] {
  return (asks ?? []).filter((a) => a.labels.task?.toLowerCase() === task.toLowerCase());
}

/** Refused draws a refusal: what is wrong, then what fixes it. */
export function Refused({ error }: { error: Refusal | null }) {
  if (!error) return null;
  return (
    <div class="refused">
      <p class="error">{error.reason}</p>
      {error.fix && <p class="small">Fix: {error.fix}</p>}
    </div>
  );
}

/**
 * useAction runs one call, and keeps its progress and its refusal. Its result
 * goes to report, which the card keeps: a finished action often leaves the
 * card's next read, so a result kept here would go with its button.
 */
export function useAction(report?: (done: string) => void) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<Refusal | null>(null);
  const [done, setDone] = useState("");
  async function run(f: () => Promise<string>) {
    setBusy(true);
    setError(null);
    setDone("");
    try {
      const said = await f();
      setDone(said);
      if (said) report?.(said);
      void refreshRuns();
    } catch (e) {
      setError(refusal(e));
    } finally {
      setBusy(false);
    }
  }
  return { busy, error, done, run };
}

function Button(props: { label: string; busy: string; report: (done: string) => void; act: () => Promise<string> }) {
  const a = useAction(props.report);
  return (
    <div class="action">
      <button type="button" disabled={a.busy} onClick={() => void a.run(props.act)}>
        {a.busy ? props.busy : props.label}
      </button>
      <Refused error={a.error} />
    </div>
  );
}

/** What a finish will do, in the words the confirmation shows. */
export function doesLine(p: FinishPreview): string {
  switch (p.does) {
    case "merge":
      return "Merges the pull request, closes the task and removes its worktree and branch.";
    case "cleanup":
      return "The pull request is merged already. This closes the task and removes its worktree and branch.";
    case "land-local":
      return "The branch was never pushed. This merges it into the local default branch and closes the task.";
    case "spike":
      return "Closes the spike without a merge and archives its report.";
    default:
      return "Closes the task. Nothing is merged.";
  }
}

/** whyNot says why a preview cannot be confirmed here, "" when it can. */
export function whyNot(p: FinishPreview): string {
  if (p.choices.length > 0) return "This finish has questions the page cannot answer yet. Finish it from a terminal.";
  if (p.does !== "merge") return "";
  if (p.checks?.state === "red") return "Its checks failed. Fix them and push, then look again.";
  if (p.checks?.state === "pending") return "Its checks are still running. Look again once they pass.";
  return "";
}

/**
 * Finish asks the daemon what the finish would do now, shows it, and sends
 * the finish only on a confirmation, naming the head that was shown. So a
 * push made meanwhile is refused, not merged unseen.
 */
export function Finish(props: { card: TaskCard; project: string; report: (done: string) => void }) {
  const { card, project } = props;
  const task = card.task?.id ?? "";
  const [preview, setPreview] = useState<FinishPreview | null>(null);
  const look = useAction();
  const finish = useAction(props.report);
  const waits = [...(card.after ? [card.after] : []), ...card.blockedBy.filter((b) => b.id !== card.after?.id)];

  const open = () =>
    look.run(async () => {
      setPreview(null);
      const r = await api.runs.finish({ project, task, preview: true });
      setPreview(r.preview ?? null);
      return "";
    });

  const confirm = () =>
    finish.run(async () => {
      const r = await api.runs.finish({ project, task, confirmHead: preview?.head ?? "" });
      setPreview(null);
      return r.commit ? `Finished. Merged as ${r.commit.slice(0, 7)}.` : "Finished.";
    });

  const blocked = preview ? whyNot(preview) : "";
  return (
    <div class="action">
      {!preview && (
        <button type="button" disabled={look.busy || finish.busy} onClick={() => void open()}>
          {look.busy ? "Reading…" : "Finish"}
        </button>
      )}
      <Refused error={look.error} />
      {preview && (
        <div class="card confirm">
          <p>{doesLine(preview)}</p>
          {preview.pr && (
            <p>
              <PrLink pr={{ url: preview.pr, number: preview.prNumber }} project={project} />
              {preview.head && <span class="muted small"> at {preview.head.slice(0, 7)}</span>}
              {preview.does === "merge" && (
                <span class={`tag checks-${preview.checks?.state || "none"}`}>
                  {preview.checks?.state ? `checks ${preview.checks.state}` : "no checks"}
                </span>
              )}
            </p>
          )}
          {preview.checks?.failed.map((f) => (
            <div key={f.name} class="failed-check">
              ✕{" "}
              {f.url ? (
                <a href={f.url} target="_blank" rel="noopener noreferrer">
                  {f.name}
                </a>
              ) : (
                f.name
              )}
            </div>
          ))}
          {preview.checks && preview.checks.running.length > 0 && (
            <p class="muted small">Running: {preview.checks.running.map((c) => c.name).join(", ")}</p>
          )}
          {waits.length > 0 && (
            <p class="small">
              Must land first: <TaskList tasks={waits} project={project} />
            </p>
          )}
          {card.handoff && (
            <p class="small">
              <a href={fileHref(project, task, card.handoff)}>Read the handoff: what this change leaves to do after it lands</a>
            </p>
          )}
          {preview.choices.map((c, i) => (
            <p key={i} class="muted small">
              {c}
            </p>
          ))}
          {blocked && <p class="error">{blocked}</p>}
          <div class="row">
            {!blocked && (
              <button type="button" disabled={finish.busy} onClick={() => void confirm()}>
                {finish.busy ? "Finishing…" : preview.does === "merge" ? "Confirm and merge" : "Confirm"}
              </button>
            )}
            <button type="button" class="quiet" disabled={finish.busy} onClick={() => setPreview(null)}>
              Cancel
            </button>
          </div>
        </div>
      )}
      <Refused error={finish.error} />
    </div>
  );
}

function Answer({ task }: { task: string }) {
  useEffect(() => {
    if (openAsks.value === null) void refreshAsks();
  }, []);
  const asks = taskAsks(openAsks.value, task);
  if (asks.length === 0) return null;
  const canAnswer = can(caller.value, P.answerAsk);
  return (
    <>
      {asks.map((a) => (
        <AskForm key={a.id} ask={a} canAnswer={canAnswer} send={sendAnswer} />
      ))}
    </>
  );
}

/**
 * Actions is what the card offers to do with its task, each with its progress
 * and its refusal. The last result is kept here and shown above them, and
 * done tells the page to read the card again, since the stage has moved.
 */
export function Actions({ card, project, done }: { card: TaskCard; project: string; done?: () => void }) {
  const task = card.task?.id ?? "";
  const [result, setResult] = useState({ task: "", text: "" });
  const report = (text: string) => {
    setResult({ task, text });
    done?.();
  };
  const actions = offered(card, caller.value);
  // a result belongs to the task it was for, and outlives the action that gave it
  const said = result.task === task ? result.text : "";
  if (!task || (actions.length === 0 && !said)) return null;
  return (
    <Section title="Actions">
      {said && <p class="ok">{said}</p>}
      {actions.map((a) => {
        switch (a.kind) {
          case CardActionKind.FINISH:
            return <Finish key={a.kind} card={card} project={project} report={report} />;
          case CardActionKind.OPEN_PR:
            return (
              <div key={a.kind} class="action">
                {card.pr?.url && (
                  <p>
                    <a href={card.pr.url} target="_blank" rel="noopener noreferrer">
                      Open the pull request to merge it
                    </a>
                  </p>
                )}
                <p class="muted small">
                  Only a person merges in this project. Merge it on the forge, and finish the task here to clean up.
                </p>
              </div>
            );
          case CardActionKind.START:
            return (
              <Button
                key={a.kind}
                label="Start"
                busy="Starting…"
                report={report}
                act={async () => {
                  const r = await api.runs.start({ project, token: task, mode: StartMode.SHIP });
                  return startReply(r, task) || `Started on ${r.branch || "its branch"}.`;
                }}
              />
            );
          case CardActionKind.RESUME:
            return (
              <Button
                key={a.kind}
                label="Resume"
                busy="Resuming…"
                report={report}
                act={async () => {
                  const r = await api.runs.resume({ project, task });
                  return r.attached ? `Batch ${r.batch} is still running.` : `Batch ${r.batch} resumed.`;
                }}
              />
            );
          case CardActionKind.SETTLE:
            return (
              <Button
                key={a.kind}
                label="Settle the open findings"
                busy="Sending…"
                report={report}
                act={async () => {
                  const r = await api.runs.forward({ project, task, text: a.command });
                  return r.note ? `Sent to the agent. ${r.note}` : "Sent to the agent.";
                }}
              />
            );
          case CardActionKind.ANSWER:
            return <Answer key={a.kind} task={task} />;
          default:
            return null;
        }
      })}
    </Section>
  );
}
