import { effect, signal } from "@preact/signals";
import { useEffect, useId, useLayoutEffect } from "preact/hooks";

import type { Ask } from "../../../gen/agents/v1/asks_pb";
import { P } from "../api";
import { closeOver, fragment, guardSteps, moves, onBack, onClosed, over, pressed, rename } from "../router";
import { caller, can } from "../session";
import { address, checking, opening, project } from "../store";
import { type Held, leaving, useHeld } from "../unsent";
import { landing, pageHref } from "./pages";

export type Panel = "new" | "start" | "audit";

/** What each panel's form calls. */
const NEEDS: Record<Panel, string> = { new: P.createTask, start: P.start, audit: P.startSkill };

/** The form that is open over the page. It has no address, so the page under it stays as it is. */
export const panel = signal<Panel | "">("");

/** The answered question that is open over the page. It is kept as it was opened, so a live read never swaps it. */
export const answered = signal<Ask | null>(null);

/** A Question is asked before what a part of the panel holds is lost. goOn does what the person wanted. */
type Question = { back: boolean; goOn: () => void };

/** closing is the question the person is being asked about the panel, null for none. */
export const closing = signal<Question | null>(null);

/** What each part of the panel would lose, by the thing it is in: a form, or a thing that is read. */
const panelHeld = signal<ReadonlyMap<string, { what: Held; inside: string }>>(new Map());

const FORM = "form";

/** usePanelHeld says what a part of the panel would lose. A part in a panel needs it in place of useUnsent, or closing the panel asks nothing. */
export function usePanelHeld(what: Held, inside = FORM) {
  const id = useId();
  useHeld(what, true);
  const put = (held: Held) => {
    if ((panelHeld.peek().get(id)?.what ?? "") === held) return;
    const next = new Map(panelHeld.peek());
    if (held) next.set(id, { what: held, inside });
    else next.delete(id);
    panelHeld.value = next;
    if (next.size === 0) closing.value = null;
  };
  useLayoutEffect(() => put(what), [what]);
  useLayoutEffect(() => () => put(""), []);
}

/** panelStake is what going on would lose. A running call comes first: its answer is on its way. */
export function panelStake(): Held {
  const all = [...panelHeld.value.values()].map((h) => h.what);
  return all.includes("answer") ? "answer" : (all[0] ?? "");
}

/** isOpen says something is over the page. */
export const isOpen = () => !!(panel.value || answered.value || over.value);

/** canOpen says the token may do what the panel is for, in a project that is known. */
export function canOpen(p: Panel): boolean {
  return !!project.value && can(caller.value, NEEDS[p]);
}

/**
 * What opened the panel first, which gets the focus back. What is opened in
 * its place later leaves it. A form says "own": it can be opened by a key or
 * from a menu that is gone by then, and the panel knows what had the focus.
 */
let opener: HTMLElement | "own" | null = null;

/** opensFrom says what the panel was opened from, while it is closed. */
export function opensFrom(el: typeof opener) {
  if (!isOpen()) opener = el;
}

export const openedFrom = () => opener;

/** What an address named for Start tasks: a flow and a pace. */
type StartWith = { flow: string; pace: string };
const NOTHING: StartWith = { flow: "", pace: "" };
export const startWith = signal(NOTHING);

export function openPanel(p: Panel, named = NOTHING) {
  if (!canOpen(p)) return;
  startWith.value = named;
  opensFrom("own");
  panel.value = p;
}

export function openAnswered(a: Ask) {
  opensFrom(pressed());
  answered.value = a;
}

/** closePanel closes a form or an answered question. What an address names goes by the router. */
export function closePanel() {
  panel.value = "";
  answered.value = null;
  closing.value = null;
}

const closeNow = () => (over.peek() ? closeOver() : closePanel());

/** askClose closes the panel, or asks first. With a question up it means Stay, because Escape reaches the panel before the question. */
export function askClose() {
  if (leaving.value) leaving.value = "";
  else if (closing.value) closing.value = null;
  else if (panelHeld.value.size > 0) closing.value = { back: false, goOn: closeNow };
  else closeNow();
}

// on a phone a panel looks like a page, so Back closes it and keeps the page under it
let away = () => {};
let was = false;
effect(() => {
  const open = !!(panel.value || answered.value);
  if (open === was) return;
  was = open;
  away();
  away = open
    ? onBack(() => {
        // what is read lies over it, and goes first
        if (over.peek()) return false;
        askClose();
        return true;
      })
    : () => {};
});

// a step back in the panel loses only what the things it drops hold. A form stays under what is read
guardSteps((left, goOn) => {
  if (![...panelHeld.peek().values()].some((h) => h.inside !== FORM && !left.includes(h.inside))) return true;
  closing.value = { back: left.length > 0, goOn };
  return false;
});

// a panel belongs to the page it was opened over
moves.subscribe(closePanel);
onClosed(closePanel);
over.subscribe(() => {
  closing.value = null;
});

/** usePanelAddress opens the panel an old address names over Now, once the project is known. */
export function usePanelAddress() {
  const { place, q } = address.value;
  const proj = project.value;
  const { is } = opening.value;
  const wait = checking.value;
  useEffect(() => {
    if (place.page !== "panel" || !proj || checking.peek() || project.peek() !== proj || is !== "open") return;
    // read before the address goes
    const named = { flow: q.get("flow") ?? "", pace: q.get("pace") ?? "" };
    rename(pageHref(landing().page) + fragment());
    openPanel(place.panel, named);
  }, [place, proj, is, wait]);
}

/** The tasks selected on the page that is up, in the order it shows them. */
export const selected = signal<string[]>([]);

/** useSelected says which tasks are selected on the page, for Start tasks to fill in. */
export function useSelected(ids: string[]) {
  // in a layout effect, because S right after a tick must find the task
  useLayoutEffect(() => {
    selected.value = ids;
  }, [ids.join(" ")]);
  useLayoutEffect(
    () => () => {
      selected.value = [];
    },
    [],
  );
}
