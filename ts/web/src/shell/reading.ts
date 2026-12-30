import { isDocument, isOver, readLink, samePlace } from "../places";
import { onTake, openOver, over, pageNow, pressed, trail } from "../router";
import { askClose, closePanel, closing, isOpen, opensFrom, panelStake } from "./panels";

/** What each thing of the panel is called, by its address, for the link back to it. */
const titles = new Map<string, string>();

export function rememberTitle(at: string, title: string) {
  titles.set(at, title);
}

/** read opens a document or a task over the page, or in the place of what the panel shows. */
export function read(to: string, from = pressed()) {
  const go = () => {
    opensFrom(from);
    closePanel();
    openOver(to, titles.get(over.peek()) ?? "");
  };
  // a form goes when something is opened in its place. A thing that is read stays, and keeps its text
  if (!over.peek() && panelStake()) closing.value = { back: false, goOn: go };
  else go();
}

/** seen is what is before the person now, to tell whether they went on while a call ran. */
export const seen = () => JSON.stringify([pageNow(), over.peek(), trail.peek().length, isOpen()]);

/**
 * A document opens over the page, and so does a task that is only mentioned.
 * A link says "page" where it leads to a document's own page. One to what is
 * up already opens nothing: under the panel it closes the panel.
 */
onTake((to, link) => {
  const opens = link.getAttribute("data-opens");
  if (opens === "page") return false;
  const at = readLink(to);
  if (!isOver(at.place)) return false;
  if (samePlace(at, readLink(pageNow()))) {
    if (isOpen()) askClose();
    return true;
  }
  if (over.peek() && samePlace(at, readLink(over.peek()))) return true;
  if (!isDocument(at.place) && opens !== "over") return false;
  read(to);
  return true;
});

