import { useEffect, useRef, useState } from "preact/hooks";

import { PickState, PickWay, type Pick, type PickProject, type PickTask } from "../../../gen/f10/v1/day_pb";
import { message, P } from "../api";
import { ago } from "../format";
import { renderMarkdown } from "../markdown";
import { choices, composeReport, initialTicks, sameTicks, tickKey, type Choice } from "../pick";
import { href } from "../router";
import { caller, can } from "../session";
import { api, rememberTitles } from "../store";
import { PrLink, Section, TaskLink } from "./common";

/** How often an open pick is read again: it writes no row for the event stream to carry. */
const POLL_MS = 5000;

const SECTIONS: [string, string][] = [
  ["near", "Close to done"],
  ["start", "To start"],
];

type Answer = (picked: Choice[], text: string) => Promise<void>;

function Offered(props: {
  project: PickProject;
  task: PickTask;
  ticked: boolean;
  disabled: boolean;
  onTick: (on: boolean) => void;
}) {
  const { task: t } = props;
  if (!t.task) return null;
  return (
    <li class="pick-task">
      {t.fixed ? (
        <span class="pick-fixed" title="Put off to today">
          ✓
        </span>
      ) : (
        <input
          type="checkbox"
          aria-label={`Pick ${t.task.title || t.task.id}`}
          checked={props.ticked}
          disabled={props.disabled}
          onChange={(e) => props.onTick((e.target as HTMLInputElement).checked)}
        />
      )}
      <div>
        <div class="pick-names">
          <TaskLink task={t.task} project={t.checkout} />
          {t.pr && <PrLink pr={t.pr} project={t.checkout} />}
        </div>
        <p class="muted small">
          {t.fixed && "Put off to today, so it is next already. "}
          {t.why}
        </p>
      </div>
    </li>
  );
}

/** Waiting says whether a standup will act on the answer, which the page cannot tell from the answer alone. */
function Waiting({ pick }: { pick: Pick }) {
  if (pick.waiting) return null;
  return (
    <p class="pick-warn">
      No standup is waiting on this page. {pick.state === PickState.OPEN ? "An answer given here is kept: " : "The answer is kept: "}
      run /f10:standup again and it takes it, with no question asked.
    </p>
  );
}

function Closed({ pick }: { pick: Pick }) {
  if (pick.state === PickState.CANCELLED) {
    return <p class="muted">This pick was closed with no answer: the standup asked another way.</p>;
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
      <p>
        {byPage ? "Answered on this page" : "Answered in the chat"} {ago(a?.at)}.
        {byPage && pick.waiting && " The standup has the answer, and writes the draft and the Day from it."}
      </p>
      {byPage && <Waiting pick={pick} />}
      {(a?.failed ?? []).map((f) => (
        <p key={f} class="error">
          Not added to the Day: {f}
        </p>
      ))}
      {days.size > 0 && (
        <p class="small">
          {[...days].map((d) => (
            <a key={d} class="pick-day" href={href("/day", { p: d, d: pick.date })}>
              The Day of {d.split("/").pop()}
            </a>
          ))}
        </p>
      )}
      <article class="prose card" dangerouslySetInnerHTML={{ __html: renderMarkdown(a?.text ?? "") }} />
    </>
  );
}

/**
 * PickBody is the pick's two steps: the tasks offered, to tick, then the
 * report with its Next section filled from the ticks, to edit and confirm.
 * With no onAnswer it is read-only.
 */
export function PickBody(props: { pick: Pick; onAnswer?: Answer }) {
  const { pick } = props;
  const [ticks, setTicks] = useState(() => initialTicks(pick));
  const [step, setStep] = useState<1 | 2>(1);
  const [text, setText] = useState("");
  // the ticks the text was composed from, and whether the person edited it since
  const composed = useRef<Set<string> | null>(null);
  const [edited, setEdited] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  if (pick.state !== PickState.OPEN) return <Closed pick={pick} />;

  const several = pick.projects.length > 1;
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
    if (!props.onAnswer) return;
    setBusy(true);
    setError("");
    try {
      await props.onAnswer(choices(pick, ticks), text);
    } catch (e) {
      setError(message(e));
    } finally {
      setBusy(false);
    }
  };

  if (step === 1) {
    return (
      <>
        <Waiting pick={pick} />
        {pick.projects.map((p) => (
          <section key={p.name} class="pick-project">
            {several && <h3>{p.name}</h3>}
            {SECTIONS.map(([section, title]) => {
              const tasks = p.tasks.filter((t) => t.section === section);
              if (tasks.length === 0) return null;
              return (
                <div key={section}>
                  <h4 class="pick-section">{title}</h4>
                  <ul class="pick-tasks">
                    {tasks.map((t) => {
                      const key = tickKey(p.name, t.task?.id ?? "");
                      return (
                        <Offered
                          key={key}
                          project={p}
                          task={t}
                          ticked={ticks.has(key)}
                          disabled={!props.onAnswer}
                          onTick={(on) => tick(key, on)}
                        />
                      );
                    })}
                  </ul>
                </div>
              );
            })}
          </section>
        ))}
        {edited && changed && (
          <p class="pick-warn">The ticks changed, so Continue writes the text again and your edits to it are lost.</p>
        )}
        {props.onAnswer ? (
          <button type="button" onClick={forward}>
            Continue
          </button>
        ) : (
          <p class="muted small">This device's token cannot answer the pick.</p>
        )}
      </>
    );
  }

  return (
    <>
      <Waiting pick={pick} />
      <div class="pick-text">
        <textarea
          aria-label="The standup's text"
          value={text}
          rows={18}
          disabled={busy}
          onInput={(e) => {
            setText((e.target as HTMLTextAreaElement).value);
            setEdited(true);
          }}
        />
        <article class="prose card" dangerouslySetInnerHTML={{ __html: renderMarkdown(text) }} />
      </div>
      {error && <p class="error">{error}</p>}
      <div class="pick-buttons">
        <button type="button" class="link" disabled={busy} onClick={() => setStep(1)}>
          Back to the tasks
        </button>
        <button type="button" disabled={busy} onClick={() => void confirm()}>
          {busy ? "Sending…" : "Confirm"}
        </button>
      </div>
    </>
  );
}

function remember(pick: Pick) {
  for (const p of pick.projects) {
    for (const t of p.tasks) {
      if (t.task) rememberTitles(t.checkout, [t.task], t.pr ? [t.pr] : []);
    }
  }
}

/** PickView is the morning's pick at /pick: read on opening, and again at an interval while the page is visible. */
export function PickView(props: { id: string }) {
  const [pick, setPick] = useState<Pick | null>(null);
  const [error, setError] = useState("");
  const [missing, setMissing] = useState(false);

  const keep = (p: Pick | undefined) => {
    if (!p) return;
    remember(p);
    setPick(p);
  };

  useEffect(() => {
    let gone = false;
    setPick(null);
    setMissing(false);
    const read = async () => {
      try {
        const res = await api.day.getPick({ id: props.id });
        if (gone) return;
        if (res.pick) keep(res.pick);
        else setMissing(true);
        setError("");
      } catch (e) {
        if (!gone) setError(message(e));
      }
    };
    void read();
    const t = setInterval(() => {
      if (document.visibilityState === "visible") void read();
    }, POLL_MS);
    return () => {
      gone = true;
      clearInterval(t);
    };
  }, [props.id]);

  const answer: Answer | undefined =
    pick && can(caller.value, P.answerPick)
      ? async (picked, text) => {
          const res = await api.day.answerPick({ id: pick.id, picked, text, way: PickWay.PAGE });
          keep(res.pick);
        }
      : undefined;

  return (
    <Section title={pick?.date ? `Start the day · ${pick.date}` : "Start the day"}>
      {error && <p class="error">{error}</p>}
      {missing && <p class="muted">No standup is asking what comes next. Run /f10:standup to start the day.</p>}
      {!pick && !error && !missing && <p class="muted">Loading…</p>}
      {/* keyed by the pick, so another pick starts from its own ticks */}
      {pick && <PickBody key={pick.id} pick={pick} onAnswer={answer} />}
    </Section>
  );
}

/** PickLine is the Day page's way back to an open pick, drawn only while one is open. */
export function PickLine() {
  const [id, setId] = useState("");
  useEffect(() => {
    if (!can(caller.value, P.pick)) return;
    let gone = false;
    api.day
      .getPick({})
      .then((res) => !gone && setId(res.pick?.state === PickState.OPEN ? res.pick.id : ""))
      .catch(() => {});
    return () => {
      gone = true;
    };
  }, []);
  if (!id) return null;
  return (
    <p class="pick-warn">
      A standup is asking what comes next. <a href={href("/pick", { id })}>Pick today's tasks</a>
    </p>
  );
}
