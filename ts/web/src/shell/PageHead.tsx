import type { ComponentChildren } from "preact";

import "./pagehead.css";

/** PageHead is a page's title, one line about what is on it, and a place for a control. */
export function PageHead(props: { title: string; line?: ComponentChildren; children?: ComponentChildren }) {
  return (
    <header class="f-head">
      <div>
        {/* it takes the focus when the part that held it is gone */}
        <h1 tabIndex={-1}>{props.title}</h1>
        {props.line && <p>{props.line}</p>}
      </div>
      {props.children}
    </header>
  );
}
