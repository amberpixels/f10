import { Code, ConnectError } from "@connectrpc/connect";
import { useEffect, useRef, useState } from "preact/hooks";

import {
  ArtifactKind,
  CardActionKind,
  type Artifact,
  type CardFinding,
  type FindingsRound,
  type TaskCard,
} from "../../../gen/f10/v1/artifacts_pb";
import { PrintedSchema } from "../../../gen/f10/v1/caller_pb";
import type { RunStatus, Subtask } from "../../../gen/f10/v1/runs_pb";
import { message, P } from "../api";
import { ago } from "../format";
import { href } from "../router";
import { caller, can } from "../session";
import { api, openAsks, rememberTitles, runs } from "../store";
import { Actions, taskAsks } from "./Actions";
import { Bundle } from "../task/Bundle";
import { SignOff } from "../task/SignOff";
import { TaskProgress } from "../task/TaskProgress";
import { bundleActions } from "./bundle";
import { NextLine } from "./Board";
import {
  Checks,
  Phases,
  PrLink,
  Section,
  SourceNotice,
  StaleTag,
  Stopped,
  TaskLink,
  TaskList,
  TaskName,
  useFollow,
} from "./common";
import { CardServices } from "./Servers";
import { Forward } from "./Start";

export function kindWord(k: ArtifactKind): string {
  return ArtifactKind[k]?.toLowerCase() ?? "file";
}

/** fileHref opens one of a task's files in the client. */
export function fileHref(project: string, task: string, a: Artifact): string {
  return href("/artifact", { p: project, t: task, k: kindWord(a.kind), n: a.name });
}

/** settled is how a finding was settled, in a word. It is open while resolve has not reached it. */
export function settled(f: CardFinding): string {
  return f.verdict || "open";
}

function FileLink(props: { project: string; task: string; file?: Artifact; children: preact.ComponentChildren }) {
  if (!props.file) return <>{props.children}</>;
  return <a href={fileHref(props.project, props.task, props.file)}>{props.children}</a>;
}

function Round({ round, project, task }: { round: FindingsRound; project: string; task: string }) {
  return (
    <div class="round">
      <p>
        <FileLink project={project} task={task} file={round.file}>
          Round {round.round}
        </FileLink>
        <span class="muted small">
          {" "}
          {[round.reviewer, round.verdict, round.file && ago(round.file.modified)].filter(Boolean).join(" · ")}
        </span>
      </p>
      {round.findings.length > 0 && (
        <ul class="list findings">
          {round.findings.map((f) => (
            <li key={f.id}>
              <span class={`tag settled-${settled(f).split(" ")[0]}`}>{settled(f)}</span> {f.title}
              {f.severity && <span class="muted small"> · {f.severity}</span>}
              {f.reason && <div class="muted small">{f.reason}</div>}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

/** seriesOf groups the rounds by their series, the open one first, as the card lists them. */
export function seriesOf(rounds: FindingsRound[]): { series: string; rounds: FindingsRound[] }[] {
  const out: { series: string; rounds: FindingsRound[] }[] = [];
  for (const r of rounds) {
    const series = r.file?.series ?? "";
    const last = out[out.length - 1];
    if (last && last.series === series) last.rounds.push(r);
    else out.push({ series, rounds: [r] });
  }
  return out;
}

/** CardBody is the card's sections, each drawn only when its part exists. */
export function CardBody(props: { card: TaskCard; project: string; live?: boolean; changed?: () => void }) {
  const { card, project, live } = props;
  const task = card.task?.id ?? "";
  const pr = card.pr;
  const review = card.review;
  const reviewLine = [
    review?.approvals ? `${review.approvals} approved` : "",
    review?.changesRequested ? `${review.changesRequested} asked for changes` : "",
    review?.open ? `${review.open} findings open` : "",
    review?.asks ? `${review.asks} asks` : "",
    review?.remoteOpen ? "a remote review is unhandled" : "",
  ].filter(Boolean);
  const series = seriesOf(card.rounds);
  const waits = [...(card.after ? [card.after] : []), ...card.blockedBy.filter((b) => b.id !== card.after?.id)];
  return (
    <>
      {pr && (
        <Section title="Pull request">
          <p>
            <PrLink pr={pr} project={project} />
            {pr.state && <span class="tag">{pr.state}</span>}
            {pr.draft && <span class="tag">draft</span>}
            {/* a run's own read of the checks, drawn above, is newer than the saved board's */}
            {!live && pr.checks && <span class={`tag checks-${pr.checks}`}>checks {pr.checks}</span>}
            {pr.mergeable && pr.mergeable !== "clean" && <span class="tag">{pr.mergeable}</span>}
          </p>
          {card.boardAt && <p class="muted small">As the board read it {ago(card.boardAt)}.</p>}
          {reviewLine.length > 0 && <p class="small">Review: {reviewLine.join(" · ")}</p>}
          {pr.text && <p class="muted small">Its description is {pr.text}.</p>}
          {card.earlierPrs.length > 0 && (
            <p class="muted small">
              Earlier:{" "}
              {card.earlierPrs.map((p, i) => (
                <span key={p.number}>
                  {i > 0 && ", "}
                  <PrLink pr={p} project={project} />
                </span>
              ))}
            </p>
          )}
        </Section>
      )}
      <CardServices runs={card.services} outside={card.outside} project={project} changed={props.changed ?? (() => {})} />
      {card.demo && (
        <Section title="Demo">
          {card.demo.report && (
            <p>
              <a href={href("/demo", { p: project, t: task })}>Open the demo report</a>
              <span class="muted small"> {ago(card.demo.report.modified)}</span>
            </p>
          )}
          {card.demo.url && (
            <p>
              <a href={card.demo.url} target="_blank" rel="noopener noreferrer">
                {card.demo.report ? "The published copy" : "Open the published demo report"}
              </a>
            </p>
          )}
        </Section>
      )}
      {(card.plan || card.spike) && (
        <Section title="Plan">
          <ul class="list">
            {[card.plan, card.spike, ...card.earlierPlans].map(
              (a) =>
                a && (
                  <li key={`${a.kind}-${a.name}`}>
                    <a href={fileHref(project, task, a)}>{a.title}</a>
                    <span class="muted small"> {ago(a.modified)}</span>
                  </li>
                ),
            )}
          </ul>
        </Section>
      )}
      {card.verdicts.length > 0 && (
        <Section title="Verdicts">
          <ul class="list">
            {card.verdicts.map((v, i) => (
              <li key={v.file?.name ?? i}>
                <FileLink project={project} task={task} file={v.file}>
                  {v.verdict || v.file?.title || "Verdict"}
                </FileLink>
                <span class="muted small"> {[v.judged && `on the ${v.judged}`, v.done].filter(Boolean).join(" · ")}</span>
                {v.reason && <div class="muted small">{v.reason}</div>}
              </li>
            ))}
          </ul>
        </Section>
      )}
      {series.length > 0 && (
        <Section title="Review findings">
          {series.map((s, i) =>
            // the first series stays open, and the older ones fold
            i === 0 ? (
              s.rounds.map((r) => <Round key={r.file?.name} round={r} project={project} task={task} />)
            ) : (
              <details key={s.series} class="done-fold">
                <summary>An earlier pull request's rounds ({s.rounds.length})</summary>
                {s.rounds.map((r) => (
                  <Round key={r.file?.name} round={r} project={project} task={task} />
                ))}
              </details>
            ),
          )}
        </Section>
      )}
      {card.handoff && (
        <Section title="Handoff">
          <p>
            <a href={fileHref(project, task, card.handoff)}>What this change leaves for whoever ships it</a>
            <span class="muted small"> {ago(card.handoff.modified)}</span>
          </p>
        </Section>
      )}
      {waits.length > 0 && (
        <Section title="Depends on">
          <p>
            <TaskList tasks={waits} project={project} />
          </p>
        </Section>
      )}
    </>
  );
}

/** offersAnswer says the card draws the task's open ask itself. */
function offersAnswer(card: TaskCard): boolean {
  return (
    card.actions.some((a) => a.kind === CardActionKind.ANSWER) &&
    can(caller.value, P.listAsks) &&
    taskAsks(openAsks.value, card.task?.id ?? "").length > 0
  );
}

/** RunRead is one answer of the run status, and key names the task it answers for. */
/**
 * PartTick declares the task's open request part one: the merge then leaves
 * the task open, and its progress says what is left. Unticking takes it back.
 */
export function PartTick(props: { card: TaskCard; project: string; task: string; done: () => void }) {
  const onCard = !!props.card.progress?.declared;
  // the card is read again from a board saved before the write, so the
  // answer stands until the card's own word agrees with it
  const [answered, setAnswered] = useState<boolean | null>(null);
  const declared = answered ?? onCard;
  const [left, setLeft] = useState(props.card.progress?.left ?? "");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (answered === onCard) setAnswered(null);
  }, [answered, onCard]);

  const send = async (undo: boolean) => {
    setBusy(true);
    setError("");
    try {
      await api.runs.declarePart({ project: props.project, task: props.task, undo, left: undo ? "" : left.trim() });
      setAnswered(!undo);
      props.done();
    } catch (e) {
      setError(message(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <section class="section part-tick">
      <label>
        <input type="checkbox" checked={declared} disabled={busy} onChange={() => void send(declared)} /> This PR is part
        one: the task stays open after it merges
      </label>
      {!declared && (
        <label class="small">
          What is left, in one line (optional)
          <input name="left" value={left} disabled={busy} onInput={(e) => setLeft((e.target as HTMLInputElement).value)} />
        </label>
      )}
      {error && <p class="error">{error}</p>}
    </section>
  );
}

type RunRead = { key: string; status: RunStatus | null; subtasks: Subtask[]; error: string };

/** ownRun is the reply's first run that is the task's own: one that names another task is not. */
export function ownRun(list: RunStatus[], task: string): RunStatus | null {
  const own = (s: RunStatus) => {
    const named = s.shipment?.task || s.run?.task || "";
    return !named || named.toUpperCase() === task.toUpperCase();
  };
  return list.find(own) ?? null;
}

/** warned is what the daemon printed before a call failed, which names the cause its error leaves out. */
function warned(e: unknown): string {
  return ConnectError.from(e)
    .findDetails(PrintedSchema)
    .map((p) => p.stderr.trim())
    .filter(Boolean)
    .join(" ");
}

async function readRun(key: string, project: string, task: string, was: RunRead | null): Promise<RunRead> {
  try {
    const res = await api.runs.getRunStatus({ project, task });
    return { key, status: ownRun(res.runs, task), subtasks: res.subtasks, error: "" };
  } catch (e) {
    // a task with no run is a normal state, which the daemon answers as not found
    if (ConnectError.from(e).code === Code.NotFound) return { key, status: null, subtasks: [], error: "" };
    // a read that failed says nothing about the run, so the one on the page stays
    const kept = was?.key === key ? was : null;
    const error = [message(e), warned(e)].filter(Boolean).join(" · ");
    return { key, status: kept?.status ?? null, subtasks: kept?.subtasks ?? [], error };
  }
}

function Subtasks({ subtasks, project }: { subtasks: Subtask[]; project: string }) {
  return (
    <Section title="Subtasks">
      <ul class="list subtasks">
        {subtasks.map((s) => (
          <li key={s.id}>
            <TaskLink task={s} project={project} />
            <span class="muted small"> {[s.stage, s.step].filter(Boolean).join(" · ")}</span>
            {s.pr && (
              <>
                {" "}
                <PrLink pr={{ url: s.pr }} project={project} />
                {s.prState && <span class="tag">{s.prState}</span>}
              </>
            )}
          </li>
        ))}
      </ul>
    </Section>
  );
}

export function TaskView(props: { root: string; task: string }) {
  const { root, task } = props;
  const key = `${root}\n${task}`;
  const [read, setRead] = useState<RunRead | null>(null);
  const [got, setGot] = useState<{ key: string; card: TaskCard | null; error: string } | null>(null);
  const c = caller.value;

  useFollow(root);

  // an action on the card moves the stage, so both parts are read again after it
  const [acted, setActed] = useState(0);

  // the run list moves with live events; the task's own read follows it
  const tick = runs.value;

  useEffect(() => {
    if (!can(c, P.card)) return;
    let gone = false;
    (async () => {
      try {
        const card = (await api.artifacts.getTaskCard({ project: root, task })).card ?? null;
        if (gone) return;
        if (card) {
          rememberTitles(
            root,
            [card.task, card.after, card.inBundle, ...card.blockedBy, ...(card.bundle?.members ?? []).map((m) => m.task)].flatMap(
              (t) => (t ? [t] : []),
            ),
            [card.pr, ...card.earlierPrs].flatMap((p) => (p ? [p] : [])),
          );
        }
        setGot({ key, card, error: "" });
      } catch (e) {
        if (!gone) setGot((was) => ({ key, card: was?.key === key ? was.card : null, error: message(e) }));
      }
    })();
    return () => {
      gone = true;
    };
  }, [root, task, tick, acted]);

  // The run status can take longer than the gap between two live events, so
  // an event never drops the read in flight: it asks for one more after it.
  const flight = useRef({ key: "", busy: false, again: false });
  const last = useRef<RunRead | null>(null);

  useEffect(() => {
    if (!can(c, P.status)) return;
    if (flight.current.busy && flight.current.key === key) {
      flight.current.again = true;
      return;
    }
    const f = { key, busy: true, again: false };
    flight.current = f;
    (async () => {
      do {
        f.again = false;
        const next = await readRun(key, root, task, last.current);
        // another task's page, or none, took the flight over
        if (flight.current !== f) return;
        rememberTitles(root, next.subtasks);
        last.current = next;
        setRead(next);
      } while (f.again);
      f.busy = false;
    })();
  }, [root, task, tick, acted]);

  useEffect(
    () => () => {
      flight.current = { key: "", busy: false, again: false };
    },
    [],
  );

  const card = got?.key === key ? got.card : null;
  const error = got?.key === key ? got.error : "";
  const run = read?.key === key ? read : null;
  const status = run?.status ?? null;
  const subtasks = run?.subtasks ?? [];
  const reading = can(c, P.status) && !run;

  const r = status?.run;
  const ref = card?.task ?? { id: task, title: status?.shipment?.title, url: status?.shipment?.url };
  const url = ref.url || status?.shipment?.url;
  return (
    <>
      <section class="section">
        <header class="section-head">
          <h2>
            <TaskName task={ref} project={root} />
          </h2>
          {status && <Phases status={status} />}
        </header>
        {error && <p class="error">{error}</p>}
        <p class="small">
          <a href={href("/project", { p: root })}>All tasks</a>
          {card?.stage && !card.progress && <span class="tag">{card.stage}</span>}
          {card && <StaleTag source="tracker" />}
          {card?.pr && <StaleTag source="host" />}
        </p>
        <TaskProgress progress={card?.progress} project={root} parts wide />
        {card?.inBundle && (
          <p class="small">
            Ships with <TaskLink task={card.inBundle} project={root} />, whose merge finishes it.
          </p>
        )}
        {/* a lead's own sign-off is in its member list below */}
        {card && !card.bundle && (
          <p class="small">
            <SignOff task={task} signOff={card.signOff} actions={bundleActions(root, "", () => setActed((n) => n + 1))} />
          </p>
        )}
        {card?.bundle && (
          <Bundle members={card.bundle.members} project={root} actions={bundleActions(root, task, () => setActed((n) => n + 1))} open />
        )}
        <SourceNotice />
        {url && (
          <p>
            <a href={url} target="_blank" rel="noopener noreferrer">
              Open it in the tracker
            </a>
          </p>
        )}
        {r && (
          <p class="muted small">
            {r.skill} {r.leaf && `at ${r.leaf}`} · {ago(r.updated)}
          </p>
        )}
        {reading && <p class="muted small">Reading its run…</p>}
        {run?.error && <p class="error">{run.error}</p>}
        {status && <Stopped status={status} />}
        {status && <Checks status={status} />}
        {!r && (card?.progress ? card.next?.command && <NextLine next={{ ...card.next, text: "" }} /> : <NextLine next={card?.next} />)}
        {/* the card answers the ask itself where it offers to, and the inbox does otherwise */}
        {r?.ask && !(card && offersAnswer(card)) && (
          <p>
            <a href="/inbox">Answer the ask</a>
          </p>
        )}
      </section>
      {card && <Actions card={card} project={root} done={() => setActed((n) => n + 1)} />}
      {card?.partOpen && can(c, P.declarePart) && (
        <PartTick card={card} project={root} task={task} done={() => setActed((n) => n + 1)} />
      )}
      {subtasks.length > 0 && <Subtasks subtasks={subtasks} project={root} />}
      {card && (
        <CardBody card={card} project={root} live={!!status?.shipment?.pr} changed={() => setActed((n) => n + 1)} />
      )}
      {status && status.gates.length > 0 && (
        <Section title="Flow">
          <ol class="gates">
            {status.gates.map((g, i) => (
              <li key={i} class={`gate ${g.state}`}>
                <span>{g.label || g.step}</span>
                <span class="muted small">
                  {g.state}
                  {g.outcome?.verdict && ` · ${g.outcome.verdict}`}
                </span>
              </li>
            ))}
          </ol>
        </Section>
      )}
      {can(c, P.forward) && r && (
        <Section title="Steer">
          <Forward root={root} task={task} />
        </Section>
      )}
    </>
  );
}
