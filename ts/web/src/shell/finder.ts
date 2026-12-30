import { signal } from "@preact/signals";

import { P } from "../api";
import { moves, onBack } from "../router";
import { caller, can } from "../session";
import { project } from "../store";
import { leaving } from "../unsent";
import { closing } from "./panels";

/** finderOpen is whether the finder of tasks is open over the page. */
export const finderOpen = signal(false);

/** canFind says there is a project to search and the token may search it. */
export const canFind = (): boolean => !!project.value && can(caller.value, P.findTasks);

export function openFinder() {
  // a question about unsent text is answered first
  if (canFind() && !leaving.value && !closing.value) finderOpen.value = true;
}

export function closeFinder() {
  finderOpen.value = false;
}

export const toggleFinder = () => (finderOpen.value ? closeFinder() : openFinder());

let away = () => {};
finderOpen.subscribe((open) => {
  away();
  away = open
    ? onBack(() => {
        closeFinder();
        return true;
      })
    : () => {};
});

moves.subscribe(closeFinder);
