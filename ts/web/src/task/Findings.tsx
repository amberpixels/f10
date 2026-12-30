import { useState } from "preact/hooks";

import type { CardFinding, CardRule, FindingsRound, GetFindingFixResponse } from "../../../gen/f10/v1/artifacts_pb";
import { ago } from "../format";
import { Fold } from "../kit/Fold";
import { Icon } from "../kit/Icon";
import "../kit/tone.css";
import { Document, LinkedText } from "./Document";
import { FixCommit } from "./FixCommit";
import { cap } from "./progress";
import "./rows.css";

/** How a finding was settled, by the first word of its verdict, with the word's colour. */
const WORDS: Record<string, [string, string]> = {
  "": ["Open", "f-warn"],
  fix: ["Fixed", "f-ok"],
  fixed: ["Fixed", "f-ok"],
  skip: ["Skipped", "f-muted"],
  skipped: ["Skipped", "f-muted"],
  ask: ["Asks you", "f-you"],
};

/** What a later round said of a finding that needs no verdict again. */
const CLOSED: Record<string, string> = { fixed: "fix", "explanation accepted": "skip" };

const first = (f: CardFinding) => f.verdict.trim().toLowerCase().split(/\W/)[0] || CLOSED[f.status] || "";

/** settled is how a finding was settled in a word, one it does not know as written. */
export function settled(f: CardFinding): string {
  return WORDS[first(f)]?.[0] ?? cap(f.verdict);
}

/** waiting says a finding is not settled: it is open, or asks the person. */
const waiting = (f: CardFinding) => ["Open", "Asks you"].includes(settled(f));

/** The rounds of a task: the last one, the ones before it for the same request, and those of finished requests. */
type Rounds = { last?: FindingsRound; before: FindingsRound[]; old: FindingsRound[] };

/**
 * roundsOf sorts a card's rounds, each group newest first. The card lists the
 * open series first, then the finished ones from the newest, and the rounds
 * of a series from its first.
 */
export function roundsOf(rounds: FindingsRound[]): Rounds {
  const series = [...new Set(rounds.map((r) => r.file?.series ?? ""))];
  const of = (s: string) => rounds.filter((r) => (r.file?.series ?? "") === s).sort((a, b) => b.round - a.round);
  const [last, ...before] = series.length > 0 ? of(series[0]) : [];
  return { last, before, old: series.slice(1).flatMap(of) };
}

/** ReadFix asks for the commit of a finding's fix, unset where the page may not ask. */
export type ReadFix = (round: FindingsRound, finding: CardFinding) => Promise<GetFindingFixResponse>;

/** Said is one part of a finding, left out when the file does not have it. */
function Said({ title, text }: { title: string; text: string }) {
  if (!text) return null;
  return (
    <div>
      <h4>{title}</h4>
      <Document text={text} />
    </div>
  );
}

const SURE: Record<string, string> = {
  confirmed: "Confirmed: the reviewer traced this failure through the code.",
  plausible: "Plausible: the reviewer could not trace every step of it.",
};

const WHY: Record<string, string> = { skip: "Why it was skipped", skipped: "Why it was skipped" };

function Whole({ f, readFix }: { f: CardFinding; readFix?: () => Promise<GetFindingFixResponse> }) {
  const said = f.verdict.trim().toLowerCase().startsWith("fix");
  return (
    <div class="more">
      <p class="f-muted">{[cap(f.severity), f.category, f.source && `from the ${f.source} review`].filter(Boolean).join(", ")}</p>
      <Said title="What is wrong" text={[cap(f.summary), f.body].filter(Boolean).join("\n\n")} />
      <Said title="How it fails" text={cap(f.failure)} />
      {f.confidence && <p>{SURE[f.confidence.toLowerCase()] ?? cap(f.confidence)}</p>}
      <Said title="The fix the reviewer proposed" text={cap(f.proposedFix)} />
      <Said title="The question" text={f.question} />
      <Said title="The answer" text={f.answer} />
      <Said title="What was changed" text={cap(f.changed)} />
      <Said title={WHY[first(f)] ?? "Why"} text={cap(f.reason)} />
      {said && <FixCommit commit={f.commit} read={readFix} />}
    </div>
  );
}

function Finding({ f, readFix }: { f: CardFinding; readFix?: () => Promise<GetFindingFixResponse> }) {
  // what it holds is drawn, and its commit asked for, once somebody opens it
  const [opened, setOpened] = useState(false);
  const more = [cap(f.severity), cap(f.changed || f.reason || f.question)].filter(Boolean).join(". ");
  return (
    <li class="f-finding">
      <details onToggle={(e) => e.currentTarget.open && setOpened(true)}>
        <summary>
          <Icon name="down" size={14} />
          <span class={`word ${WORDS[first(f)]?.[1] ?? "f-muted"}`}>{settled(f)}</span>
          <div class="grow">
            <b>{f.title}</b>
            {more && <p class="f-muted brief">{more}</p>}
            {f.where && <p class="f-muted mono">{f.where}</p>}
          </div>
        </summary>
        {opened && <Whole f={f} readFix={readFix} />}
      </details>
    </li>
  );
}

const STATES: Record<string, [string, string]> = {
  held: ["Held", "f-ok"],
  broken: ["Broken", "f-bad"],
  "not settled": ["Not settled", "f-muted"],
};

function Rules({ rules }: { rules: CardRule[] }) {
  const counts = Object.keys(STATES).flatMap((s) => {
    const n = rules.filter((r) => r.state === s).length;
    return n > 0 ? [`${n} ${s}`] : [];
  });
  return (
    <Fold summary={`The task's rules${counts.length > 0 ? `: ${counts.join(", ")}` : ""}`}>
      <ul class="f-rows">
        {rules.map((r, i) => (
          <li key={i}>
            {STATES[r.state] && <span class={`word ${STATES[r.state][1]}`}>{STATES[r.state][0]}</span>}
            <div class="grow">
              <LinkedText text={r.text} />
              {r.note && (
                <p class="f-muted">
                  <LinkedText text={cap(r.note)} />
                </p>
              )}
            </div>
          </li>
        ))}
      </ul>
    </Fold>
  );
}

function Round({ round, href, readFix }: { round: FindingsRound; href: (r: FindingsRound) => string | undefined; readFix?: ReadFix }) {
  const said = [round.reviewer && `by ${round.reviewer}`, ago(round.file?.modified)].filter(Boolean).join(", ");
  return (
    <div class="f-round" data-round={round.round}>
      <p class="f-small f-muted">
        Round {round.round}
        {said && `, ${said}`}
      </p>
      {round.findings.length > 0 ? (
        <ul class="f-rows">
          {round.findings.map((f) => (
            <Finding key={f.id} f={f} readFix={readFix && (() => readFix(round, f))} />
          ))}
        </ul>
      ) : round.verdict ? (
        <p>It found nothing.</p>
      ) : (
        <p>
          Its findings could not be read. {round.file && <a href={href(round)}>Open the file</a>}
        </p>
      )}
      {(round.rules.length > 0 || round.sections.length > 0) && (
        <div>
          {round.rules.length > 0 && <Rules rules={round.rules} />}
          {round.sections.map((s) => (
            <Fold key={s.title} summary={s.title}>
              <Document text={s.text} />
            </Fold>
          ))}
        </div>
      )}
    </div>
  );
}

const count = (n: number, one: string, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;

/**
 * Findings is what the last review found and how each finding was settled,
 * with the earlier rounds folded. A fold with a finding that still waits
 * starts open, since nothing that waits may be hidden.
 */
export function Findings({ rounds, href, readFix }: { rounds: FindingsRound[]; href: (r: FindingsRound) => string | undefined; readFix?: ReadFix }) {
  const { last, before, old } = roundsOf(rounds);
  if (!last) return null;
  const list = (rs: FindingsRound[]) => rs.map((r) => <Round key={r.file?.name ?? r.round} round={r} href={href} readFix={readFix} />);
  const left = before.flatMap((r) => r.findings).filter(waiting).length;
  return (
    <>
      <Round round={last} href={href} readFix={readFix} />
      {before.length > 0 && (
        <Fold summary={count(before.length, "earlier round") + (left > 0 ? `, ${count(left, "finding")} still waiting` : "")} open={left > 0}>
          {list(before)}
        </Fold>
      )}
      {old.length > 0 && <Fold summary={`${count(old.length, "round")} of earlier requests`}>{list(old)}</Fold>}
    </>
  );
}
