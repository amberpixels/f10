import { useEffect, useState } from "preact/hooks";

import {
  ArtifactKind,
  CardActionKind,
  type Artifact,
  type CardFinding,
  type FindingsRound,
  type TaskCard,
} from "../../../gen/f10/v1/artifacts_pb";
import type { RunStatus } from "../../../gen/f10/v1/runs_pb";
import { message, P } from "../api";
import { ago } from "../format";
import { href } from "../router";
import { caller, can } from "../session";
import { api, openAsks, rememberTitles, runs } from "../store";
import { Actions, taskAsks } from "./Actions";
import { NextLine } from "./Board";
import { Checks, Phases, PrLink, Section, SourceNotice, StaleTag, Stopped, TaskList, TaskName, useFollow } from "./common";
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
export function CardBody({ card, project, live }: { card: TaskCard; project: string; live?: boolean }) {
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

export function TaskView(props: { root: string; task: string }) {
  const { root, task } = props;
  const [status, setStatus] = useState<RunStatus | null>(null);
  const [card, setCard] = useState<TaskCard | null>(null);
  const [error, setError] = useState("");
  const c = caller.value;

  useFollow(root);

  // an action on the card moves the stage, so the card is read again after it,
  // whether or not this token may read the runs
  const [acted, setActed] = useState(0);

  // the run list moves with live events; the task's own read follows it
  const tick = runs.value;

  useEffect(() => {
    let gone = false;
    (async () => {
      try {
        const [st, res] = await Promise.all([
          can(c, P.status) ? api.runs.getRunStatus({ project: root, task }) : null,
          can(c, P.card) ? api.artifacts.getTaskCard({ project: root, task }) : null,
        ]);
        if (gone) return;
        const got = res?.card ?? null;
        if (got) {
          rememberTitles(
            root,
            [got.task, got.after, ...got.blockedBy].flatMap((t) => (t ? [t] : [])),
            [got.pr, ...got.earlierPrs].flatMap((p) => (p ? [p] : [])),
          );
        }
        setStatus(st?.runs[0] ?? null);
        setCard(got);
        setError("");
      } catch (e) {
        if (!gone) setError(message(e));
      }
    })();
    return () => {
      gone = true;
    };
  }, [root, task, tick, acted]);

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
          {card?.stage && <span class="tag">{card.stage}</span>}
          {card && <StaleTag source="tracker" />}
          {card?.pr && <StaleTag source="host" />}
        </p>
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
        {status && <Stopped status={status} />}
        {status && <Checks status={status} />}
        {!r && <NextLine next={card?.next} />}
        {/* the card answers the ask itself where it offers to, and the inbox does otherwise */}
        {r?.ask && !(card && offersAnswer(card)) && (
          <p>
            <a href="/inbox">Answer the ask</a>
          </p>
        )}
      </section>
      {card && <Actions card={card} project={root} done={() => setActed((n) => n + 1)} />}
      {card && <CardBody card={card} project={root} live={!!status?.shipment?.pr} />}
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

