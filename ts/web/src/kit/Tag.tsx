import type { ComponentChildren } from "preact";

import { Icon, type IconName } from "./Icon";
import "./tag.css";
import "./tone.css";

/** What a colour says: whose it is, or how it went. None is muted. */
export type Tone = "you" | "agent" | "ok" | "warn" | "bad" | "merged";

/** Tag is one short fact in coloured words, with no pill. A row has one at most. */
export function Tag({ tone, icon, children }: { tone?: Tone; icon?: IconName; children: ComponentChildren }) {
  return (
    <span class={`f-tag f-${tone ?? "muted"}`}>
      {icon && <Icon name={icon} size={14} />}
      {children}
    </span>
  );
}
