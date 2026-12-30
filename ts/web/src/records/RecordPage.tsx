import type { ComponentChildren } from "preact";

import { EmptyState } from "../kit/EmptyState";
import { Facts } from "../kit/Facts";
import { Notice } from "../kit/Notice";
import { Skeleton } from "../kit/Skeleton";
import type { List } from "../places";
import { hrefTo } from "../store";
import "../task/document.css";
import "../task/taskheader.css";
import "./records.css";
import type { RecordRead } from "./useRecord";

/** RecordPage is what an explain and an audit share: a head with the way back to their list, then the facts and the text. */
export function RecordPage(props: {
  read: RecordRead;
  back: { page: List; label: string };
  project: string;
  title: string;
  facts: [name: string, value: ComponentChildren][];
  children?: ComponentChildren;
}) {
  const { read, back, project, title } = props;
  return (
    <article class="f-doc-page f-record">
      <header class="f-doc-head">
        <a class="f-back" href={hrefTo(project, { page: back.page })}>
          Back to {back.label}
        </a>
        <h1 tabIndex={-1}>{title}</h1>
      </header>
      {read.gone && <EmptyState title="No record has this name">It was removed, or the address belongs to another project.</EmptyState>}
      {read.error && !read.gone && <Notice tone="bad">The record was not read: {read.error}</Notice>}
      {!read.got && !read.error && <Skeleton of="text" rows={12} />}
      {read.got && (
        <>
          <Facts rows={props.facts} />
          {props.children}
        </>
      )}
    </article>
  );
}

/** untitled is a text without the title its page shows already. Any other title stays. */
export function untitled(text: string, title: string): string {
  const [first, ...rest] = text.replace(/^\s+/, "").split("\n");
  return first.startsWith("# ") && first.slice(2).trim() === title.trim() ? rest.join("\n") : text;
}
