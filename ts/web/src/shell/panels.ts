import { signal } from "@preact/signals";
import { useEffect, useLayoutEffect } from "preact/hooks";

import { P } from "../api";
import { fragment, moves, onBack, rename } from "../router";
import { caller, can } from "../session";
import { address, checking, opening, project } from "../store";
import { type Held, leaving, useHeld } from "../unsent";
import { landing, pageHref } from "./pages";

export type Panel = "new" | "start" | "audit";

/** What each panel's form calls. */
const NEEDS: Record<Panel, string> = { new: P.createTask, start: P.start, audit: P.startSkill };

/** The panel that is open over the page. It has no address, so the page under it stays as it is. */
export const panel = signal<Panel | "">("");

/** closing says the person is being asked whether to close the panel and lose what it holds. */
export const closing = signal(false);

const panelHeld = signal<Held>("");

/** usePanelHeld says what the panel's form would lose. A form in a panel needs it in place of useUnsent, or closing the panel asks nothing. */
export function usePanelHeld(what: Held) {
  useHeld(what, true);
  useLayoutEffect(() => {
    panelHeld.value = what;
    if (!what) closing.value = false;
  }, [what]);
  useLayoutEffect(
    () => () => {
      panelHeld.value = "";
    },
    [],
  );
}

/** panelStake is what closing the panel would lose. */
export const panelStake = (): Held => panelHeld.value;

/** canOpen says the token may do what the panel is for, in a project that is known. */
export function canOpen(p: Panel): boolean {
  return !!project.value && can(caller.value, NEEDS[p]);
}

export function openPanel(p: Panel) {
  if (canOpen(p)) panel.value = p;
}

export function closePanel() {
  panel.value = "";
  closing.value = false;
}

/** askClose closes the panel, or asks first. With a question up it means Stay, because Escape reaches the panel before the question. */
export function askClose() {
  if (leaving.value) leaving.value = "";
  else if (closing.value) closing.value = false;
  else if (panelHeld.value) closing.value = true;
  else closePanel();
}

// on a phone a panel looks like a page, so Back closes it and keeps the page under it
let away = () => {};
let was = false;
panel.subscribe((p) => {
  if (!!p === was) return;
  was = !!p;
  away();
  away = p
    ? onBack(() => {
        askClose();
        return true;
      })
    : () => {};
});

// a panel belongs to the page it was opened over
moves.subscribe(closePanel);

/** usePanelAddress opens the panel an old address names over Now, once the project is known. */
export function usePanelAddress() {
  const { place } = address.value;
  const proj = project.value;
  const { is } = opening.value;
  const wait = checking.value;
  useEffect(() => {
    if (place.page !== "panel" || !proj || checking.peek() || project.peek() !== proj || is !== "open") return;
    rename(pageHref(landing().page) + fragment());
    openPanel(place.panel);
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
