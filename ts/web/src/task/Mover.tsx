import type { Progress } from "../../../gen/f10/v1/board_pb";
import "../kit/tone.css";
import { MoveText } from "./links";
import "./mover.css";
import { cap, moverWord, type Side, sideOf } from "./progress";

/** Mark is the block of whose move it is: yellow, blue, or empty and dashed. A word always goes with it. */
export function Mark({ side }: { side: Side }) {
  return side === "none" ? null : <span class={`f-mark f-${side}`} aria-hidden="true" />;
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
  const said = side === "you" && under === "you" && !!p.move;
  return (
    <span class={side === "none" ? "f-muted" : `f-${side}`}>
      {who && <span class={said ? "f-sr" : undefined}>{p.move ? `${who}: ` : who}</span>}
      {p.move && <MoveText text={said || !who ? cap(p.move) : p.move} project={project} />}
    </span>
  );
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
