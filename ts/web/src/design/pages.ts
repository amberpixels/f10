import { controls } from "./pages/controls";
import { foundations } from "./pages/foundations";
import { frame } from "./pages/frame";
import { parts } from "./pages/parts";
import { screens } from "./pages/screens";
import { start } from "./pages/start";
import { widgets } from "./pages/widgets";
import type { Page, Section } from "./types";

/** Every page of the stylebook, in the order it is listed. A new part gets its page here. */
export const sections: Section[] = [
  { slug: "start", title: "Start", pages: start },
  { slug: "foundations", title: "Foundations", pages: foundations },
  { slug: "controls", title: "Controls", pages: controls },
  { slug: "parts", title: "Task parts", pages: parts },
  { slug: "frame", title: "Frame", pages: frame },
  { slug: "widgets", title: "Widgets", pages: widgets },
  { slug: "screens", title: "Screens", pages: screens },
];

/** find is the page at "section/page", the first page for "". */
export function find(at: string): Page | undefined {
  if (!at) return sections[0].pages[0];
  const [section, slug, ...more] = at.split("/");
  return more.length > 0 ? undefined : sections.find((s) => s.slug === section)?.pages.find((p) => p.slug === slug);
}
