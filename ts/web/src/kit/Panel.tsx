import type { ComponentChildren } from "preact";

import "./panel.css";

/** Panel is one thing on a surface of its own. tab is the yellow tab of the panel that needs you. label names it as a place on the page. */
export function Panel(props: { tab?: string; label?: string; children: ComponentChildren }) {
  const { tab, label } = props;
  const panel = <div class="f-panel">{props.children}</div>;
  if (!tab && !label) return panel;
  const Box = label ? "section" : "div";
  return (
    <Box class={tab ? "f-tabbed" : undefined} aria-label={label}>
      {tab && <span class="tab">{tab}</span>}
      {panel}
    </Box>
  );
}
