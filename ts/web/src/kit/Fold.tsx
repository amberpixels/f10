import type { ComponentChildren } from "preact";

import "./fold.css";
import { Icon } from "./Icon";

/** Fold hides what is finished or rarely needed, behind a line that says what and how many. open is only how it starts. */
export function Fold(props: {
  summary: ComponentChildren;
  open?: boolean;
  id?: string;
  onToggle?: (open: boolean) => void;
  children?: ComponentChildren;
}) {
  return (
    <details id={props.id} class="f-fold" open={props.open} onToggle={(e) => props.onToggle?.(e.currentTarget.open)}>
      <summary>
        <Icon name="down" size={14} />
        {props.summary}
      </summary>
      {props.children}
    </details>
  );
}
