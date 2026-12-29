import type { ComponentChildren } from "preact";
import { useEffect, useRef, useState } from "preact/hooks";

import type { Check, FinishPreview } from "../../../gen/f10/v1/runs_pb";
import { useAction } from "../action";
import type { Refusal } from "../api";
import { Button } from "../kit/Button";
import { Icon } from "../kit/Icon";
import { Notice } from "../kit/Notice";
import { PrLink, TaskLink, type TaskLike } from "./links";
import "./finishpanel.css";

/** What a finish will do, in the words the confirmation shows. */
export function doesLine(p: FinishPreview): string {
  switch (p.does) {
    case "merge":
      return "Merges the pull request, closes the task, and removes its worktree and branch.";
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

/** CheckList is checks by name, each with its log where the host gives one. */
export function CheckList({ checks, failed }: { checks: Check[]; failed?: boolean }) {
  return (
    <ul class="f-checks">
      {checks.map((c) => (
        <li key={c.name}>
          <Icon name={failed ? "cross" : "run"} class={failed ? "f-bad" : "f-agent"} />
          {c.url ? (
            <a href={c.url} target="_blank" rel="noopener noreferrer" aria-label={`${c.name}, opens in a new tab`}>
              {c.name} <Icon name="out" size={12} />
            </a>
          ) : (
            c.name
          )}
          <span class="f-sr">{failed ? "failed" : "still running"}</span>
        </li>
      ))}
    </ul>
  );
}

const heading = (p: FinishPreview, blocked: string) => {
  if (p.does === "merge") return blocked ? "This cannot merge yet" : "Merge and finish this task?";
  if (blocked) return "This cannot be finished here";
  return p.does === "cleanup" ? "Clean up after this task?" : "Finish this task?";
};

/** What a finish asks of the daemon. Each fails with the daemon's own refusal. */
export type FinishCalls = {
  /** preview reads what the finish would do now, and changes nothing. */
  preview: () => Promise<FinishPreview | undefined>;
  /** confirm finishes, at the head that was shown, and answers what came of it. */
  confirm: (head: string) => Promise<string>;
};

/** A Look is what is known of a finish: what it would do, and what runs or was refused. */
export type Look = { preview: FinishPreview | null; looking: boolean; busy: boolean; errors: (Refusal | null)[] };

/** FinishView draws a confirmation. Whoever holds the look keeps it, so a page can outlast the row this stands in. */
export function FinishView(props: {
  look: Look;
  project: string;
  label?: string;
  /** What must land first, and the way to what is left to do after: both from the card. */
  waits: TaskLike[];
  handoff?: string;
  /** Said in the preview's place, with its own key, where nothing can be confirmed here. */
  instead?: { title: string; text: string; key?: ComponentChildren };
  onConfirm: () => void;
  onLook: () => void;
  onClose: () => void;
}) {
  const { look, project, waits, handoff, instead, onConfirm, onLook, onClose } = props;
  const { preview, looking, busy, errors } = look;
  const box = useRef<HTMLDivElement>(null);
  // the panel and not its key, so a second Enter merges nothing
  useEffect(() => box.current?.focus(), []);

  const blocked = preview ? whyNot(preview) : "";
  const state = preview?.checks?.state;
  const row = (name: string, inside: ComponentChildren) => (
    <p>
      {name} {inside}
    </p>
  );
  return (
    <div
      class="f-finish"
      role="group"
      aria-label={props.label ?? "Finish this task"}
      tabIndex={-1}
      ref={box}
      onKeyDown={(e) => {
        if (e.key !== "Escape" || e.defaultPrevented || busy) return;
        e.preventDefault();
        e.stopPropagation();
        onClose();
      }}
    >
      {!preview && looking && <p class="f-muted">Reading what this would do…</p>}
      {instead && (
        <>
          <h3>{instead.title}</h3>
          <p>{instead.text}</p>
        </>
      )}
      {preview && (
        <>
          <h3>{heading(preview, blocked)}</h3>
          {!blocked && <p>{doesLine(preview)}</p>}
          {preview.pr && (
            <p class="request">
              <PrLink pr={{ url: preview.pr, number: preview.prNumber, state: "open", checks: state }} />
              {preview.head && <span class="f-id">at {preview.head.slice(0, 7)}</span>}
              {preview.does === "merge" && <span class="f-muted">{state ? `checks ${state}` : "no checks"}</span>}
            </p>
          )}
          {!!preview.checks?.failed.length && <CheckList checks={preview.checks.failed} failed />}
          {!!preview.checks?.running.length && <CheckList checks={preview.checks.running} />}
          {waits.length > 0 &&
            row(
              "Must land first:",
              waits.map((t, i) => (
                <span key={t.id}>
                  {i > 0 && ", "}
                  <TaskLink task={t} project={project} inline />
                </span>
              )),
            )}
          {handoff && (
            <p>
              <a href={handoff}>Read what is left to do after it lands</a>
            </p>
          )}
          {preview.choices.map((c) => (
            <p key={c} class="f-muted">
              {c}
            </p>
          ))}
          {blocked && <p class="blocked">{blocked}</p>}
        </>
      )}
      <div class="keys">
        {instead?.key}
        {preview && !blocked && (
          <Button kind="primary" size="large" busy={busy} busyLabel="Finishing…" onClick={onConfirm}>
            {preview.does === "merge" ? "Confirm and merge" : "Confirm"}
          </Button>
        )}
        {(blocked || errors.some(Boolean)) && (
          <Button size="large" busy={looking} busyLabel="Reading…" onClick={onLook}>
            Look again
          </Button>
        )}
        <Button kind="quiet" size="large" disabled={busy} onClick={onClose}>
          Cancel
        </Button>
      </div>
      {errors.map(
        (e, i) =>
          e && (
            <Notice key={i} tone="bad" fix={e.fix}>
              {e.reason}
            </Notice>
          ),
      )}
    </div>
  );
}

/**
 * FinishPanel confirms a finish, in place of the key that asked. It shows
 * what the daemon says the finish would do now, and confirms at the head it
 * showed. So a push made meanwhile is refused, not merged unseen.
 */
export function FinishPanel(props: {
  calls: FinishCalls;
  project: string;
  waits: TaskLike[];
  handoff?: string;
  /** What the finish did, once it is through. */
  done: (said: string) => void;
  close: () => void;
  /** Moves while the finish itself runs. */
  working?: (on: boolean) => void;
}) {
  const { calls, project, waits, handoff, close } = props;
  const [preview, setPreview] = useState<FinishPreview | null>(null);
  const look = useAction();
  const finish = useAction(props.done);

  const read = () =>
    look.run(async () => {
      setPreview((await calls.preview()) ?? null);
      return "";
    });
  useEffect(() => void read(), []);

  const confirm = async () => {
    props.working?.(true);
    await finish.run(() => calls.confirm(preview?.head ?? ""));
    props.working?.(false);
  };

  return (
    <FinishView
      look={{ preview, looking: look.busy, busy: finish.busy, errors: [look.error, finish.error] }}
      project={project}
      waits={waits}
      handoff={handoff}
      onConfirm={() => void confirm()}
      onLook={() => void read()}
      onClose={close}
    />
  );
}
