import { Icon } from "../kit/Icon";
import { Mark } from "../task/Mover";
import "./flow.css";
import type { FlowStep } from "./words";

/** Flow is the steps of a task's flow, the one it is at marked with whose move it is. */
export function Flow({ steps }: { steps: FlowStep[] }) {
  return (
    <ol class="f-gates" aria-label="Flow">
      {steps.map((s, i) => (
        <li key={i} class={s.kind} aria-current={s.kind === "now" ? "step" : undefined}>
          <span class="sign">
            {s.kind === "done" && <Icon name="check" size={14} class="f-ok" />}
            {s.kind === "now" && <Mark side={s.side} />}
          </span>
          <span class="name">{s.name}</span>
          <span class="f-muted">{s.word}</span>
        </li>
      ))}
    </ol>
  );
}
