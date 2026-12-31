import type { ComponentChildren } from "preact";

import "./settings.css";

/** SettingList is settings that belong together, with an optional title and one line. */
export function SettingList(props: { title?: string; about?: ComponentChildren; children: ComponentChildren }) {
  return (
    <section class="f-setlist" aria-label={props.title}>
      {props.title && <h3>{props.title}</h3>}
      {props.about && <p class="f-muted">{props.about}</p>}
      <ul>{props.children}</ul>
    </section>
  );
}
