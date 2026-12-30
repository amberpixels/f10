import { useMemo } from "preact/hooks";

import { renderMarkdown } from "../markdown";
import "./document.css";

/** Document is a text to read, 68 characters a line: markdown, or plain text as it was written. */
export function Document({ text, plain }: { text: string; plain?: boolean }) {
  const html = useMemo(() => (plain ? "" : renderMarkdown(text, true)), [text, plain]);
  if (plain) return <pre class="f-doc">{text}</pre>;
  return <article class="f-doc" dangerouslySetInnerHTML={{ __html: html }} />;
}

/**
 * bodyOf is a task's text without what its page's header says already: the
 * title it opens with, and the line of its state, its date and its address.
 */
export function bodyOf(markdown: string): string {
  const lines = markdown.replace(/^\s+/, "").split("\n");
  const skip = () => {
    while (lines.length > 0 && !lines[0].trim()) lines.shift();
  };
  if (lines[0]?.startsWith("# ")) lines.shift();
  skip();
  if (/ · (created \d|https?:)/.test(lines[0] ?? "")) lines.shift();
  skip();
  return lines.join("\n");
}
