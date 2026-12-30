import type { ComponentChildren } from "preact";
import { useState } from "preact/hooks";

import { Icon } from "../kit/Icon";
import "../kit/tone.css";
import "./openrow.css";
import "./rows.css";

/** OpenRow is a finding in a list of rows: short, and opened in place to all it holds, which is drawn only then. */
export function OpenRow(props: {
  /** Its state in a word, with the word's colour. */
  word: string;
  tone: string;
  title: string;
  brief?: string;
  where?: string;
  /** What became of it, shown whether it is open or not. */
  links?: ComponentChildren[];
  children: ComponentChildren;
}) {
  const [opened, setOpened] = useState(false);
  return (
    <li class="f-finding">
      <details onToggle={(e) => e.currentTarget.open && setOpened(true)}>
        <summary>
          <Icon name="down" size={14} />
          <span class={`word ${props.tone}`}>{props.word}</span>
          <div class="grow">
            <b>{props.title}</b>
            {props.brief && <p class="f-muted">{props.brief}</p>}
            {props.where && <p class="f-muted mono brief">{props.where}</p>}
          </div>
        </summary>
        {opened && <div class="more">{props.children}</div>}
      </details>
      {!!props.links?.length && <p class="became">Became {props.links.flatMap((l, i) => (i > 0 ? [", ", l] : [l]))}</p>}
    </li>
  );
}
