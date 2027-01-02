import { useEffect, useState } from "preact/hooks";

import type { Progress } from "../../../gen/f10/v1/board_pb";
import "../kit/tone.css";
import { fullText, MoveText } from "./links";
import "./mover.css";
import { ageOf, cap, isSlow, moverWord, type Side, sideOf } from "./progress";

/** Mark is the block of whose move it is: yellow, blue, or empty and dashed. A word always goes with it. */
export function Mark({ side }: { side: Side }) {
  return side === "none" ? null : <span class={`f-mark f-${side}`} aria-hidden="true" />;
}

/** Age is how long the step the move names has run, kept current while it is on the page, and whether that is slow. */
export function Age({ progress }: { progress: Progress }) {
  const [, beat] = useState(0);
  const timed = !!progress.since;
  useEffect(() => {
    if (!timed) return;
    const t = setInterval(() => beat((n) => n + 1), 10_000);
    return () => clearInterval(t);
  }, [timed]);
  if (!timed) return null;
  return <span>{`, ${ageOf(progress)}${isSlow(progress) ? ", slow" : ""}`}</span>;
}

/**
 * MoveLine is whose move it is and what it is. under is the group it stands
 * in: under "Your move" the word You is for a screen reader alone.
 */
export function MoveLine(props: { progress: Progress; mine?: boolean; project: string; under?: Side }) {
  const { progress: p, mine, project, under } = props;
  const side = sideOf(p, mine);
  const who = moverWord(p, mine);
  if (!who && !p.move) return null;
  // the move then names a workspace, whose label can hold the task's own id
  const plain = p.agentWait ? () => false : undefined;
  const whole = `${who && `${who}: `}${p.move}`;
  const said = side === "you" && under === "you" && !!p.move;
  return (
    <span
      class={`f-moveline ${side === "none" ? "f-muted" : `f-${side}`}`}
      // a row may cut the line, so the whole of it is here
      title={p.move ? (plain ? whole : fullText(whole, project)) : undefined}
    >
      {who && <span class={said ? "f-sr" : undefined}>{p.move ? `${who}: ` : who}</span>}
      {p.move && <MoveText text={said || !who ? cap(p.move) : p.move} project={project} only={plain} />}
      {p.move && <Age progress={p} />}
    </span>
  );
}

/** GuessNote says what the question mark after a step means, nothing for a step that has none. */
export function GuessNote({ progress }: { progress?: Progress }) {
  return progress?.guessed ? <span class="f-muted">Commits after the review are not counted here.</span> : null;
}

/** Mover is a MoveLine after its mark, nothing for a task with no move to tell. */
export function Mover(props: { progress: Progress; mine?: boolean; project: string }) {
  if (!props.progress.mover && !props.progress.move) return null;
  return (
    <span class="f-mover">
      <Mark side={sideOf(props.progress, props.mine)} />
      <MoveLine {...props} />
    </span>
  );
}
