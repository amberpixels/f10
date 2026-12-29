import type { ComponentChildren } from "preact";

import { PageHead } from "./PageHead";
import "./pageframe.css";

/** PageFrame is a page's head and its parts under it, evenly spaced. end is a control at the end of the head. */
export function PageFrame(props: { title: string; lead?: ComponentChildren; end?: ComponentChildren; children?: ComponentChildren }) {
  return (
    <div class="f-page">
      <PageHead title={props.title} line={props.lead}>
        {props.end}
      </PageHead>
      {props.children}
    </div>
  );
}
