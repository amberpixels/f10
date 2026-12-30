import { bodyOf, Document } from "../../task/Document";
import { sections } from "../pages";
import { behaviour, concepts, principles } from "../texts";
import type { Page } from "../types";

const text = (words: () => string) => () => (
  <div data-text>
    <Document text={bodyOf(words())} />
  </div>
);

/** linked is the concepts with the name of each component as a link to its page. */
export function linked(): string {
  const at = new Map(sections.flatMap((s) => s.pages.flatMap((p) => (p.text ? [[p.text, `/design/${s.slug}/${p.slug}`] as const] : []))));
  return concepts.replace(/\b[A-Z][A-Za-z]+\b(?=[^|\n]*\|\s*$)/gm, (name) => (at.has(name) ? `[${name}](${at.get(name)})` : name));
}

export const start: Page[] = [
  { slug: "principles", title: "Principles", draw: text(() => principles) },
  { slug: "behaviour", title: "How a screen behaves", draw: text(() => behaviour) },
  { slug: "concepts", title: "Concepts", draw: text(linked) },
];
