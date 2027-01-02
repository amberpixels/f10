import type { Progress } from "../../../gen/f10/v1/board_pb";
import { Icon } from "../kit/Icon";
import "../kit/tone.css";
import { aheadText, overText, sideOf, stepLabel, STEPS, stepText } from "./progress";
import "./steps.css";

const place = (i: number, at: number) => (i < at ? "past" : i === at ? "at" : "ahead");

/**
 * Steps is how far a task is, the block it is in drawn in the mover's
 * colour. wide is the task page's, with a name under each block and a date
 * where dates has one for that step.
 */
export function Steps(props: { progress?: Progress; mine?: boolean; wide?: boolean; dates?: Partial<Record<string, string>> }) {
  const { progress: p, mine, wide, dates } = props;
  const at = p ? STEPS.indexOf(p.step) : -1;
  if (!p || at < 0) return null;
  const side = `f-${sideOf(p, mine)}`;
  const label = stepLabel(p, mine);
  // no mover's colour is left in a finished one, so it has a look of its own
  const done = at === STEPS.length - 1;
  const check = done && <Icon name="check" size={13} class="f-ok" />;
  if (wide)
    return (
      <ol class={done ? "f-road done" : "f-road"} aria-label={label}>
        {STEPS.map((s, i) => (
          <li key={s} class={place(i, at)} aria-current={i === at ? "step" : undefined}>
            <i class={i === at ? side : undefined} />
            <b>
              {i === at && check}
              {i === at ? stepText(p) : i < at ? overText(s) : aheadText(s)}
            </b>
            {dates?.[s] && <small>{dates[s]}</small>}
          </li>
        ))}
      </ol>
    );
  return (
    // one image to a screen reader, or the step would be read twice
    <span class="f-stepbox" role="img" aria-label={label}>
      <span class="name">
        {check}
        {stepText(p)}
      </span>
      <span class={done ? "f-steps done" : `f-steps ${side}`}>
        {STEPS.map((s, i) => (
          <i key={s} class={place(i, at)} />
        ))}
      </span>
    </span>
  );
}
