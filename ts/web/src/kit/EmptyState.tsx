import type { ComponentChildren } from "preact";

import "./emptystate.css";

/** EmptyState is nothing here: what is true, what would fill it, and one next step if there is one. */
export function EmptyState(props: { title: string; action?: ComponentChildren; children?: ComponentChildren }) {
  return (
    <div class="f-empty">
      <b>{props.title}</b>
      {props.children}
      {props.action && <div class="act">{props.action}</div>}
    </div>
  );
}
