import type { ComponentChildren } from "preact";

import "./panel.css";

/** Panel is one thing on a surface of its own. tab is the yellow tab of the panel that needs you. */
export function Panel(props: { tab?: string; children: ComponentChildren }) {
  const panel = <div class="f-panel">{props.children}</div>;
  if (!props.tab) return panel;
  return (
    <div class="f-tabbed">
      <span class="tab">{props.tab}</span>
      {panel}
    </div>
  );
}
