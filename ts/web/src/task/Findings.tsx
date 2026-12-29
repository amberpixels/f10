import type { CardFinding, FindingsRound } from "../../../gen/f10/v1/artifacts_pb";
import { when } from "../format";
import { Fold } from "../kit/Fold";
import "../kit/tone.css";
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

const first = (f: CardFinding) => f.verdict.trim().toLowerCase().split(/\W/)[0];

/** settled is how a finding was settled in a word, one it does not know as written. */
export function settled(f: CardFinding): string {
  return WORDS[first(f)]?.[0] ?? cap(f.verdict);
}

/** waiting says a finding is not settled: it is open, or asks the person. */
const waiting = (f: CardFinding) => ["Open", "Asks you"].includes(settled(f));

/** The rounds of a task: the last one, the ones before it for the same request, and those of finished requests. */
export type Rounds = { last?: FindingsRound; before: FindingsRound[]; old: FindingsRound[] };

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

function Round({ round, href }: { round: FindingsRound; href: (r: FindingsRound) => string }) {
  const said = [round.reviewer && `by ${round.reviewer}`, when(round.file?.modified)].filter(Boolean).join(", ");
  return (
    <div class="f-round" data-round={round.round}>
      <p class="f-small f-muted">
        Round {round.round}
        {said && `, ${said}`}
      </p>
      {round.findings.length > 0 ? (
        <ul class="f-rows">
          {round.findings.map((f) => {
            const more = [cap(f.severity), cap(f.reason)].filter(Boolean).join(". ");
            return (
              <li key={f.id}>
                <span class={`word ${WORDS[first(f)]?.[1] ?? "f-muted"}`}>{settled(f)}</span>
                <div class="grow">
                  <b>{f.title}</b>
                  {(more || f.where) && (
                    <p class="f-muted">
                      {more} {f.where && <span class="mono">{f.where}</span>}
                    </p>
                  )}
                </div>
              </li>
            );
          })}
        </ul>
      ) : round.verdict ? (
        <p>It found nothing.</p>
      ) : (
        <p>
          Its findings could not be read. {round.file && <a href={href(round)}>Open the file</a>}
        </p>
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
export function Findings({ rounds, href }: { rounds: FindingsRound[]; href: (r: FindingsRound) => string }) {
  const { last, before, old } = roundsOf(rounds);
  if (!last) return null;
  const list = (rs: FindingsRound[]) => rs.map((r) => <Round key={r.file?.name ?? r.round} round={r} href={href} />);
  const left = before.flatMap((r) => r.findings).filter(waiting).length;
  return (
    <>
      <Round round={last} href={href} />
      {before.length > 0 && (
        <Fold summary={count(before.length, "earlier round") + (left > 0 ? `, ${count(left, "finding")} still waiting` : "")} open={left > 0}>
          {list(before)}
        </Fold>
      )}
      {old.length > 0 && <Fold summary={`${count(old.length, "round")} of earlier requests`}>{list(old)}</Fold>}
    </>
  );
}
