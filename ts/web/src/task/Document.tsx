import { createContext } from "preact";
import { useContext, useMemo } from "preact/hooks";

import { type LookOf, renderLine, renderMarkdown } from "../markdown";
import { linksKnown, project } from "../store";
import "./document.css";
import { lookIn } from "./linklook";
import "./links.css";

/** TextProject is the project the texts are of, "" for the tab's own. The tasks they name are looked up in it. */
export const TextProject = createContext("");

/** useLinked is HTML with links, made again when more is known of what they lead to. */
function useLinked(draw: (lookOf: LookOf) => string, by: unknown[]): { __html: string } {
  const of = useContext(TextProject) || project.value;
  const html = useMemo(() => draw(lookIn(of)), [...by, of, linksKnown.value]);
  // the same object for the same text, so a selection in it outlives a redraw
  return useMemo(() => ({ __html: html }), [html]);
}

/** Document is a text to read, 68 characters a line: markdown, or plain text as it was written. */
export function Document({ text, plain }: { text: string; plain?: boolean }) {
  const html = useLinked((lookOf) => (plain ? "" : renderMarkdown(text, true, lookOf)), [text, plain]);
  if (plain) return <pre class="f-doc">{text}</pre>;
  return <article class="f-doc" dangerouslySetInnerHTML={html} />;
}

/** LinkedText is a line of plain words, with each address in it drawn as in a Document. */
export function LinkedText({ text }: { text: string }) {
  return <span class="f-linked" dangerouslySetInnerHTML={useLinked((lookOf) => renderLine(text, lookOf), [text])} />;
}

/** bodyOf is a text without the title it opens with. */
export const bodyOf = (markdown: string) => markdown.replace(/^\s*# .*\n+/, "");
