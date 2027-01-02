import { useEffect, useRef, useState } from "preact/hooks";

import type { TaskCard } from "../../../gen/f10/v1/artifacts_pb";
import type { Run } from "../../../gen/f10/v1/runs_pb";
import { useAction } from "../action";
import { Button } from "../kit/Button";
import { Icon } from "../kit/Icon";
import { Notice } from "../kit/Notice";
import { Panel } from "../kit/Panel";
import { useKeys } from "../shell/keys";
import type { TaskKey } from "./action";
import { CopyKey } from "./CopyKey";
import { type FinishCalls, FinishPanel } from "./FinishPanel";
import { MoveText, type TaskLike } from "./links";
import { Age, Mark } from "./Mover";
import { type Allowed, asksYou, keysOf, pageSide, waitsInPane } from "./move";
import "./movepanel.css";
import { cap, isSlow, moverWord } from "./progress";

/** The calls behind the panel's keys. Each answers what to say once it is through. */
export type MoveCalls = FinishCalls & {
  start: () => Promise<string>;
  resume: () => Promise<string>;
  send: (command: string) => Promise<string>;
};

/** stopped is why the task's run stands still and what unblocks it, without what the move already says. */
function stopped(run: Run | undefined, move: string): string[] {
  if (!run) return [];
  const unsaid = (s: string) => !!s && !move.toLowerCase().includes(s.toLowerCase());
  return [
    unsaid(run.wait) ? `Waiting on ${run.wait}` : "",
    unsaid(run.note) ? run.note : "",
    unsaid(run.next) ? `Next: ${run.next}` : "",
  ].filter(Boolean);
}

/**
 * MovePanel says whose move a task is and what it is, with the one key to
 * press when it is yours. An agent's question stands in its place. A move
 * that is not yours has no yellow tab and no yellow key, and what you may
 * still do stays.
 */
export function MovePanel(props: {
  card: TaskCard;
  project: string;
  may: Allowed;
  calls: MoveCalls;
  run?: Run;
  /** A branch of the task is on this machine, undefined while that is being read. */
  here?: boolean;
  /** The task has an open question, whose card the page draws in the panel's place. */
  asking: boolean;
  /** Where a question is answered when no form is here. */
  inbox?: string;
  waits: TaskLike[];
  handoff?: string;
  /** Something moved, so the page reads itself again. */
  changed: () => void;
}) {
  const { card, project, may, calls, run, asking, inbox, waits, handoff } = props;
  const here = card.agentHere ?? props.here;
  const p = card.progress;
  const move = p?.move || card.next?.text || "";
  // the board says so only while the inbox holds the question: the run keeps it after the answer
  const question = !asking && asksYou(p);
  const { keys, review, openPr, byHand } = keysOf(card, may, { asking: asking || question, here });

  const [said, setSaid] = useState("");
  const [finishing, setFinishing] = useState(false);
  const [working, setWorking] = useState(false);
  // a command just sent is not what to press first, until the move has changed
  const [sent, setSent] = useState("");
  const [pressed, setPressed] = useState("");
  const row = useRef<HTMLDivElement>(null);
  const back = useRef(false);

  const report = (text: string) => {
    setSaid(text);
    props.changed();
  };
  const a = useAction(report);
  useEffect(() => setSent(""), [move]);

  // it stays as a plain key, or one the agent dropped could not be sent again
  const isSent = (k: TaskKey) => k.kind === "forward" && k.command === sent;
  const finish = keys.find((k) => k.kind === "finish");
  const open = finishing && (!!finish || working);
  // one that a live read closed stays closed when the key comes back
  useEffect(() => {
    if (finishing && !open) setFinishing(false);
  }, [finishing, open]);

  useEffect(() => {
    if (open || !back.current) return;
    back.current = false;
    row.current?.querySelector("button")?.focus();
  }, [open]);

  const press = async (k: TaskKey) => {
    if (a.busy) return;
    if (k.kind === "finish") {
      setSaid("");
      return setFinishing(true);
    }
    setPressed(k.label);
    const taken = await a.run(() => (k.kind === "start" ? calls.start() : k.kind === "resume" ? calls.resume() : calls.send(k.command)));
    if (taken && k.kind === "forward") setSent(k.command);
  };
  const r = review && here && !isSent(review) && !open ? review : undefined;
  useKeys(r ? [{ key: "R", label: r.label, run: () => void press(r) }] : []);

  const side = pageSide(p);
  const yours = side === "you";
  const theirs = p && !yours && !question ? moverWord(p, true) : "";
  const what = p?.about?.what || move;
  const why = p?.about?.why ?? "";
  // what the run stopped on is being settled by the step under way
  const notes = p?.since ? [] : stopped(run, move);
  // while the branch is looked for, nobody knows whether there is an agent to send to
  const unsure = !!review && here === undefined;
  const lead = keys.find((k) => !isSent(k));
  const command = lead ? lead.command : sent ? "" : card.next?.command;

  const refused = a.error && (
    <Notice tone="bad" fix={a.error.fix}>
      {a.error.reason}
    </Notice>
  );
  const buttons = (primary: boolean) =>
    keys.map((k, i) => (
      <Button
        key={k.label}
        kind={primary && i === 0 && !unsure && !isSent(k) ? "primary" : undefined}
        size={primary && i === 0 ? "large" : undefined}
        busy={a.busy && pressed === k.label}
        disabled={a.busy && pressed !== k.label}
        onClick={() => void press(k)}
      >
        {isSent(k) ? "Send it again" : k.label}
      </Button>
    ));
  const link = (href: string | undefined, label: string, primary: boolean, out = false) => (
    <a
      class={primary ? "f-btn primary large" : "f-btn"}
      href={href}
      {...(out && { target: "_blank", rel: "noopener noreferrer", "aria-label": `${label}, opens in a new tab` })}
    >
      {label}
      {out && <Icon name="out" size={12} />}
    </a>
  );

  const nothing = !open && !asking && !question && !move && keys.length === 0 && !openPr && notes.length === 0 && !card.next?.command;
  if (nothing && !said && !a.error) return null;
  return (
    <div class="f-move">
      {said && <Notice tone="ok">{said}</Notice>}
      {asking && (keys.length > 0 || a.error) && (
        <div class="keys" ref={open ? undefined : row}>
          {!open && buttons(false)}
          {refused}
        </div>
      )}
      {(asking ? open : !nothing) && (
        <Panel label={yours || question ? "Your move" : "Whose move it is"} tab={yours || question ? "Your move" : undefined}>
          {!asking && (
            <div class="say">
              <h2>
                {theirs && <Mark side={side} />}
                <span>
                  {theirs && `${theirs}: `}
                  {question ? "Answer the question" : what ? <MoveText text={theirs ? what : cap(what)} project={project} /> : "Next step"}
                  {p && !question && <Age progress={p} />}
                </span>
              </h2>
              {!question && why && (
                <p>
                  {/* a workspace's label can hold the task's own id, and is no link to it */}
                  <MoveText text={cap(why)} project={project} only={waitsInPane(p) ? () => false : undefined} />
                </p>
              )}
              {!question && p && isSlow(p) && p.look && (
                <p class="f-small f-muted">
                  It takes longer than it usually does. Look at{" "}
                  {/^https?:/.test(p.look) ? (
                    <a href={p.look} target="_blank" rel="noopener noreferrer">
                      its run
                    </a>
                  ) : (
                    <code>{p.look}</code>
                  )}
                  .
                </p>
              )}
              {question && run?.ask && <p>{run.ask}</p>}
              {waitsInPane(p) && <p class="f-small f-muted">It cannot be answered from here.</p>}
              {notes.map((n) => (
                <p key={n} class="f-small f-muted">
                  <MoveText text={n} project={project} />
                </p>
              ))}
              {byHand && <p class="f-small f-muted">Only a person merges in this project. Merge it on its host, then finish the task here to clean up.</p>}
              {command && !question && !open && (
                <p class="f-small f-muted command">
                  {lead ? "Runs" : "Next:"} <code>{command}</code>
                  {lead?.kind === "forward" && " in the task's agent."}
                  {!lead && <CopyKey text={command} label="Copy the command" />}
                </p>
              )}
            </div>
          )}
          {open ? (
            <FinishPanel
              calls={calls}
              project={project}
              waits={waits}
              handoff={handoff}
              working={setWorking}
              done={(text) => {
                setFinishing(false);
                report(text);
              }}
              close={() => {
                back.current = true;
                setFinishing(false);
              }}
            />
          ) : (
            !asking && (
              <div class="keys" ref={row}>
                {question && link(inbox, "Answer it in the Inbox", true)}
                {openPr && link(card.pr?.url ?? "", openPr, yours && !question, true)}
                {buttons(yours && !question && !openPr)}
              </div>
            )
          )}
          {!asking && refused}
        </Panel>
      )}
    </div>
  );
}
