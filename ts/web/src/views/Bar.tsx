import type { Progress } from "../../../gen/f10/v1/board_pb";
import { PrLink, TaskLink } from "./common";

/** The steps of a task's road, in order, as the board names them. */
export const STEPS = ["idea", "planned", "built", "reviewed", "ready", "done"];

const NAMES: Record<string, string> = {
  idea: "Idea",
  planned: "Planned",
  built: "Built",
  reviewed: "Reviewed",
  ready: "Ready",
  done: "Done",
};

/** The mark before each mover's word, so the three read apart with no colour. */
const MARKS: Record<string, string> = { person: "▸", agent: "◆", blocked: "‖" };

/**
 * moverWord is whose move it is in a word: "you" for the reader's own,
 * else the person's name, "agent" or "blocked". mine says the row is the
 * reader's, which makes its person's move theirs.
 */
export function moverWord(p: Progress, mine = false): string {
  switch (p.mover) {
    case "person":
      return p.viewer || mine ? "you" : p.who || "someone";
    case "agent":
      return "agent";
    case "blocked":
      return "blocked";
    default:
      return "";
  }
}

/** stepText is the step with its round and part: "Reviewed · review 2 · part 2". */
export function stepText(p: Progress): string {
  const out = [(NAMES[p.step] ?? p.step) + (p.guessed ? "?" : "")];
  if (p.round > 1) out.push(`review ${p.round}`);
  if (p.part > 1) out.push(`part ${p.part}`);
  return out.join(" · ");
}

/** barLabel is the whole bar as one sentence, which a screen reader gets for the strip of steps. */
export function barLabel(p: Progress, mine = false): string {
  const at = STEPS.indexOf(p.step);
  const who = moverWord(p, mine);
  const move = who ? `, ${who}${p.move ? `: ${p.move}` : ""}` : "";
  return `${stepText(p)}, step ${at + 1} of ${STEPS.length}${move}`;
}

const TASK_ID = /\b[A-Z][A-Z0-9]*-T?\d+\b/g;

/** MoveText is a move line with each task it names drawn by name, as every page draws a task. */
function MoveText({ text, project }: { text: string; project: string }) {
  const out: preact.ComponentChild[] = [];
  let from = 0;
  for (const m of text.matchAll(TASK_ID)) {
    out.push(text.slice(from, m.index), <TaskLink key={m.index} task={{ id: m[0] }} project={project} />);
    from = m.index + m[0].length;
  }
  out.push(text.slice(from));
  return <>{out}</>;
}

/**
 * Bar is how far a task is and whose move it is: six steps, the one it is
 * in, then the mover and the move. The colour follows the mover, and so do a
 * word and a mark, and a blocked bar's step is hatched. With parts it lists
 * the task's merged requests under the bar.
 */
export function Bar(props: { progress?: Progress; mine?: boolean; project: string; parts?: boolean }) {
  const p = props.progress;
  if (!p || !STEPS.includes(p.step)) return null;
  const at = STEPS.indexOf(p.step);
  const who = moverWord(p, props.mine);
  return (
    <div class={`bar mover-${p.mover || "none"}`} data-step={p.step} data-mover={p.mover}>
      <span class="bar-steps" role="img" aria-label={barLabel(p, props.mine)}>
        {STEPS.map((s, i) => (
          <span key={s} class={`bar-step ${i < at ? "passed" : i === at ? "at" : "ahead"}`} title={NAMES[s]} />
        ))}
      </span>
      <span class="bar-step-name">{stepText(p)}</span>
      {who && (
        <span class="bar-move">
          <span class="bar-mover">
            <span aria-hidden="true">{MARKS[p.mover]} </span>
            {who}
          </span>
          {p.move && (
            <span>
              : <MoveText text={p.move} project={props.project} />
            </span>
          )}
        </span>
      )}
      {p.guessed && <span class="muted small"> (commits after the review are not counted here)</span>}
      {props.parts && p.parts.length > 0 && (
        <span class="bar-parts muted small">
          merged before:{" "}
          {p.parts.map((part, i) => (
            <span key={part.number}>
              {i > 0 && ", "}
              <PrLink pr={{ number: part.number, url: part.url }} project={props.project} />
            </span>
          ))}
        </span>
      )}
      {props.parts && p.left && p.move !== p.left && <span class="bar-parts small">Left: {p.left}</span>}
    </div>
  );
}
