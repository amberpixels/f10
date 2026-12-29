import { useEffect, useRef, useState } from "preact/hooks";

import { PickState, PickWay, type Pick, type PickTask } from "../../../gen/f10/v1/day_pb";
import { type Refusal, refusal } from "../api";
import { ago } from "../format";
import { Button } from "../kit/Button";
import { Checkbox } from "../kit/Checkbox";
import { EmptyState } from "../kit/EmptyState";
import { Field } from "../kit/Field";
import { Fold } from "../kit/Fold";
import { Notice } from "../kit/Notice";
import { choices, composeReport, initialTicks, sameTicks, tickKey, type Choice } from "../pick";
import { href } from "../router";
import { useUnsent } from "../unsent";
import { Document } from "./Document";
import { PrLink, TaskLink } from "./links";
import "./standuppick.css";

const SECTIONS: [string, string][] = [
  ["near", "Close to done"],
  ["start", "To start"],
];

export type Answer = (picked: Choice[], text: string) => Promise<void>;

function Offer(props: { task: PickTask; ticked: boolean; onTick?: (on: boolean) => void }) {
  const { task: t, onTick } = props;
  if (!t.task) return null;
  return (
    <li class="f-offer">
      {onTick && (
        <Checkbox label={`Pick ${t.task.title || t.task.id}`} hideLabel checked={t.fixed || props.ticked} disabled={t.fixed} onChange={onTick} />
      )}
      <TaskLink task={t.task} project={t.checkout}>
        <span class="f-muted">
          {t.fixed && "Put off to today, so it is next already. "}
          {/* with a checkbox its tick says this */}
          {!onTick && t.ticked && !t.fixed && "In today's plan already. "}
          {t.why}
        </span>
      </TaskLink>
      {t.pr && <PrLink pr={t.pr} />}
    </li>
  );
}

function Offers(props: { pick: Pick; ticks: Set<string>; onTick?: (key: string, on: boolean) => void }) {
  const { pick, ticks, onTick } = props;
  const several = pick.projects.length > 1;
  const Head = several ? "h4" : "h3";
  return (
    <>
      {pick.projects.map((p) => (
        <section key={p.name} class="f-offers">
          {several && <h3 class="project">{p.name}</h3>}
          {SECTIONS.map(([section, title]) => {
            const tasks = p.tasks.filter((t) => t.section === section);
            if (tasks.length === 0) return null;
            return (
              <div key={section}>
                <Head class="head">{title}</Head>
                <ul>
                  {tasks.map((t) => {
                    const key = tickKey(p.name, t.task?.id ?? "");
                    return <Offer key={key} task={t} ticked={ticks.has(key)} onTick={onTick && ((on) => onTick(key, on))} />;
                  })}
                </ul>
              </div>
            );
          })}
        </section>
      ))}
    </>
  );
}

/** Waiting says whether a standup will act on the answer, which the page cannot tell from the answer alone. */
function Waiting({ pick }: { pick: Pick }) {
  if (pick.waiting) return null;
  return (
    <Notice tone="warn">
      No standup is waiting on this page. {pick.state === PickState.OPEN ? "An answer given here is kept: " : "The answer is kept: "}
      run /f10:standup again and it takes it, with no question asked.
    </Notice>
  );
}

/** Kept is a text that was being edited when the pick ended without it. */
function Kept({ text }: { text: string }) {
  return (
    <div>
      <Notice tone="warn">The pick ended while you were editing, and your text was not sent.</Notice>
      <Fold summary="Your text, to copy" open>
        <div class="kept">
          <Document text={text} plain />
        </div>
      </Fold>
    </div>
  );
}

/** Gone is a pick the daemon no longer has. */
export function Gone() {
  return (
    <EmptyState title="This pick is gone">
      <p>An open pick is kept for a day, and an answered one for a week. Run /f10:standup to start the day.</p>
    </EmptyState>
  );
}

function Closed({ pick }: { pick: Pick }) {
  if (pick.state === PickState.CANCELLED) {
    return <Notice>This pick was closed with no answer: the standup asked another way.</Notice>;
  }
  const a = pick.answer;
  const byPage = a?.way === PickWay.PAGE;
  const days = new Set<string>();
  for (const c of a?.picked ?? []) {
    const proj = pick.projects.find((p) => p.name === c.project);
    for (const t of proj?.tasks ?? []) if (c.tasks.includes(t.task?.id ?? "")) days.add(t.checkout);
  }
  return (
    <>
      <Notice tone="ok">
        {byPage ? "Answered on this page" : "Answered in the chat"} {ago(a?.at)}.
        {byPage && pick.waiting && " The standup has the answer, and writes the draft and the Day from it."}
      </Notice>
      {byPage && <Waiting pick={pick} />}
      {(a?.failed ?? []).map((f) => (
        <Notice key={f} tone="bad">
          Not added to the Day: {f}
        </Notice>
      ))}
      {days.size > 0 && (
        <p class="days">
          {[...days].map((d) => (
            <a key={d} href={href("/day", { p: d, d: pick.date })}>
              The Day of {d.split("/").pop()}
            </a>
          ))}
        </p>
      )}
      <Document text={a?.text ?? ""} />
    </>
  );
}

/**
 * StandupPick is the pick's two steps. The first lists the tasks offered, to
 * tick. The second shows the report with its Next section filled from the
 * ticks, to edit and confirm. gone says the daemon no longer has the pick.
 * With no onAnswer it is read-only.
 */
export function StandupPick(props: { pick: Pick; gone?: boolean; onAnswer?: Answer }) {
  const { pick, gone, onAnswer } = props;
  const [ticks, setTicks] = useState(() => initialTicks(pick));
  const [step, setStep] = useState<1 | 2>(1);
  const [text, setText] = useState("");
  // the ticks the text was composed from, and whether the person edited it since
  const composed = useRef<Set<string> | null>(null);
  const [edited, setEdited] = useState(false);
  const [busy, setBusy] = useState(false);
  const [refused, setRefused] = useState<Refusal | null>(null);
  const title = useRef<HTMLHeadingElement>(null);
  const drawn = useRef<1 | 2>(1);

  const open = pick.state === PickState.OPEN && !gone;
  useUnsent(open && edited && !!onAnswer);

  useEffect(() => {
    // the button that was pressed is gone with its step
    if (drawn.current !== step) title.current?.focus();
    drawn.current = step;
  }, [step]);

  if (!open) {
    return (
      <div class="f-standup">
        {/* first, because an answer can be long and this is what the person would miss */}
        {edited && text !== pick.answer?.text && <Kept text={text} />}
        {gone ? <Gone /> : <Closed pick={pick} />}
      </div>
    );
  }

  const tick = (key: string, on: boolean) => {
    const next = new Set(ticks);
    if (on) next.add(key);
    else next.delete(key);
    setTicks(next);
  };
  const changed = composed.current !== null && !sameTicks(composed.current, ticks);

  const forward = () => {
    if (composed.current === null || changed) {
      setText(composeReport(pick, ticks));
      composed.current = new Set(ticks);
      setEdited(false);
    }
    setStep(2);
  };

  const confirm = async () => {
    if (!onAnswer) return;
    setBusy(true);
    setRefused(null);
    try {
      await onAnswer(choices(pick, ticks), text);
    } catch (e) {
      setRefused(refusal(e));
    } finally {
      setBusy(false);
    }
  };

  if (step === 1) {
    return (
      <div class="f-standup">
        <Waiting pick={pick} />
        <h2 ref={title} tabIndex={-1}>
          What comes next
        </h2>
        <Offers pick={pick} ticks={ticks} onTick={onAnswer && tick} />
        {edited && changed && (
          <Notice tone="warn">The ticks changed, so "Write the report" writes the text again and your edits to it are lost.</Notice>
        )}
        {onAnswer && (
          <div class="acts">
            <Button kind="primary" size="large" onClick={forward}>
              Write the report
            </Button>
          </div>
        )}
      </div>
    );
  }

  return (
    <div class="f-standup">
      <Waiting pick={pick} />
      <h2 ref={title} tabIndex={-1}>
        The report
      </h2>
      <div class="f-report">
        <Field
          label="Text"
          multiline
          rows={18}
          disabled={busy}
          value={text}
          onInput={(v) => {
            setText(v);
            setEdited(true);
          }}
        />
        <section class="preview" aria-label="Preview">
          <h3>Preview</h3>
          <Document text={text} />
        </section>
      </div>
      <div class="acts">
        <Button kind="primary" size="large" busy={busy} busyLabel="Sending" onClick={() => void confirm()}>
          Confirm
        </Button>
        <Button kind="quiet" size="large" disabled={busy} onClick={() => setStep(1)}>
          Back to the tasks
        </Button>
      </div>
      {refused && (
        <Notice tone="bad" fix={refused.fix}>
          {refused.reason}
        </Notice>
      )}
    </div>
  );
}
