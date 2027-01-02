import type { ComponentChildren } from "preact";
import { useLayoutEffect } from "preact/hooks";

import type { Filter } from "../places";
import { hrefTo } from "../store";
import "../task/document.css";
import "../task/taskheader.css";
import { useSurface } from "./surface";

/**
 * DocHead is the top of a document: the way back to its list and its title.
 * In the panel the title is the panel's own, and closing is the way back.
 * children stand over the title, and in the panel over the text.
 */
export function DocHead(props: { title: string; back?: { filter: Filter; label: string }; project?: string; children?: ComponentChildren }) {
  const { title, back, project = "", children } = props;
  const on = useSurface();
  useLayoutEffect(() => on.title(title), [title]);
  if (on.over) return <>{children}</>;
  return (
    <header class="f-doc-head">
      {back && (
        <a class="f-back" href={hrefTo(project, { page: "artifacts", filter: back.filter })}>
          Back to {back.label}
        </a>
      )}
      {children}
      <h1 tabIndex={-1}>{title}</h1>
    </header>
  );
}
