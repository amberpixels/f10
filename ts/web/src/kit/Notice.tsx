import type { ComponentChildren } from "preact";

import { Icon, type IconName } from "./Icon";
import "./notice.css";
import "./tone.css";

const ICONS: Record<string, IconName> = { ok: "check", warn: "warn", bad: "cross" };

/** Notice is what a call answered, or a source that failed: what happened, then the fix. It stands where the action was. */
export function Notice(props: {
  tone?: "ok" | "warn" | "bad";
  fix?: ComponentChildren;
  action?: ComponentChildren;
  children: ComponentChildren;
}) {
  const { tone, fix, action, children } = props;
  return (
    <div class="f-notice" role={tone === "bad" ? "alert" : "status"}>
      <Icon name={ICONS[tone ?? ""] ?? "run"} class={`f-${tone ?? "muted"}`} />
      <p>
        {children}
        {fix && <span class="f-muted"> {fix}</span>}
      </p>
      {action}
    </div>
  );
}
