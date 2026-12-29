import type { Progress } from "../../../gen/f10/v1/board_pb";
import { PrLink } from "./links";
import { GuessNote, Mover } from "./Mover";
import { STEPS } from "./progress";
import { Steps } from "./Steps";
import "./taskprogress.css";

/**
 * TaskProgress is how far a task is and whose move it is. With parts it also
 * says what merged before the current part and what that part leaves.
 */
export function TaskProgress(props: { progress?: Progress; mine?: boolean; project: string; parts?: boolean; wide?: boolean }) {
  const { progress: p, mine, project, parts, wide } = props;
  if (!p || !STEPS.includes(p.step)) return null;
  return (
    <div class={wide ? "f-progress wide" : "f-progress"} data-step={p.step} data-mover={p.mover}>
      <Steps progress={p} mine={mine} wide={wide} />
      <Mover progress={p} mine={mine} project={project} />
      {p.guessed && (
        <span class="also">
          <GuessNote progress={p} />
        </span>
      )}
      {parts && p.parts.length > 0 && (
        <span class="also f-muted">
          Merged before:
          {p.parts.map((part) => (
            <PrLink key={part.number} pr={{ number: part.number, url: part.url }} />
          ))}
        </span>
      )}
      {parts && p.left && p.move !== p.left && <span class="also">Left: {p.left}</span>}
    </div>
  );
}
