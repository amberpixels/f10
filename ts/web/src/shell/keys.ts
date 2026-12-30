import { signal } from "@preact/signals";
import { useEffect, useRef } from "preact/hooks";

import { P } from "../api";
import { isFind, keyOf, mac } from "../chord";
import { caller, can } from "../session";
import { leave } from "../unsent";
import { canFind, toggleFinder } from "./finder";
import { useSurface } from "./surface";
import { pageHref, placeNow } from "./pages";
import { canOpen, openPanel } from "./panels";
import { canSwitch, switcherOpen } from "./ProjectSwitcher";

/**
 * A Key is a shortcut and its button in the key bar. shown is what the button
 * prints for a key whose name is no letter, and unlisted is a second key for
 * what another one lists. last puts it after the page's other keys, whichever
 * came up first. chord is a key held with Cmd or Ctrl, which its letter alone never runs.
 */
export type Key = { key: string; label: string; run: () => void; shown?: string; unlisted?: boolean; last?: boolean; chord?: boolean };

const own = signal<Key[]>([]);
/** The keys of what is read in the panel. The page's own wait while it is open. */
const inPanel = signal<Key[]>([]);

/** useKeys adds a page's keys while the page is up. They come first in the bar. What is read in the panel has its own while it is shown. */
export function useKeys(keys: Key[]) {
  const now = useRef(keys);
  now.current = keys;
  const { over, shown } = useSurface();
  useEffect(() => {
    if (!shown) return;
    const to = over ? inPanel : own;
    const mine = keys.map((k, i) => ({ ...k, run: () => now.current[i]?.run() }));
    to.value = [...to.peek(), ...mine];
    return () => {
      to.value = to.peek().filter((k) => !mine.includes(k));
    };
  }, [shown, JSON.stringify(keys.map((k) => [k.key, k.label]))]);
}

type Field = () => HTMLElement | null;

const finder = signal<Field | null>(null);
/** Set on the way to a page whose search takes the focus once it is up. */
let wanted = false;

/** useFind says which field of the page `/` puts the focus in, undefined for none now. */
export function useFind(field: Field | undefined) {
  const now = useRef(field);
  now.current = field;
  useEffect(() => {
    if (!field) return;
    const mine: Field = () => now.current?.() ?? null;
    finder.value = mine;
    if (wanted) mine()?.focus();
    wanted = false;
    return () => {
      if (finder.peek() === mine) finder.value = null;
    };
  }, [!!field]);
}

function find() {
  const field = finder.value?.();
  if (field) return field.focus();
  if (!can(caller.value, P.candidates) || placeNow().page === "candidates") return;
  wanted = true;
  leave(pageHref("candidates"));
}

/** allKeysOpen is the panel that lists every key. */
export const allKeysOpen = signal(false);

/** keysNow is the shortcuts that do something here, for this token. */
export function keysNow(): Key[] {
  const c = caller.value;
  return [
    ...own.value.filter((k) => !k.last),
    ...own.value.filter((k) => k.last),
    ...(canOpen("new") ? [{ key: "N", label: "New task", run: () => openPanel("new") }] : []),
    ...(canOpen("start") ? [{ key: "S", label: "Start tasks", run: () => openPanel("start") }] : []),
    ...(canSwitch() ? [{ key: "P", label: "Project", run: () => (switcherOpen.value = true) }] : []),
    ...(canFind() ? [{ key: "K", shown: mac() ? "⌘K" : "Ctrl K", label: "Find a task", run: toggleFinder, chord: true }] : []),
    ...(finder.value || can(c, P.candidates) ? [{ key: "/", label: "Search", run: find }] : []),
    { key: "?", label: "All keys", run: () => (allKeysOpen.value = true) },
  ];
}

const PANEL = ".f-drawer";

/** Where a letter is text, or belongs to an open list or panel. */
const TYPING =
  "input, textarea, select, [contenteditable], [role=combobox], [role=menu], [role=listbox], [role=dialog], [role=alertdialog]";

/** typing says a press is text, or belongs to an open list or panel. A box that is ticked or picked takes no letters. */
export function typing(el: Element | null): boolean {
  const at = el?.matches?.("input[type=checkbox], input[type=radio]") ? el.parentElement : el;
  return !!at?.closest?.(TYPING);
}

/** taken says a press already does something where the focus is: Enter on a link or a key, an arrow in what scrolls sideways. */
function taken(key: string, el: Element | null): boolean {
  if (key === "ENTER") return !!el?.closest?.("a, button, summary");
  if (key !== "ARROWLEFT" && key !== "ARROWRIGHT") return false;
  if (el?.matches?.("input")) return true;
  for (let at = el; at && at !== document.body && at !== document.documentElement; at = at.parentElement) {
    if (at.scrollWidth > at.clientWidth && /auto|scroll/.test(getComputedStyle(at).overflowX)) return true;
  }
  return false;
}

/** onKey runs the shortcut a press names, unless the press is meant for something else. */
export function onKey(e: KeyboardEvent) {
  // before what keeps letters out of fields and panels: this one works there too
  if (!e.defaultPrevented && isFind(e) && canFind()) {
    // or the browser would go to its own search
    e.preventDefault();
    if (!e.repeat) toggleFinder();
    return;
  }
  if (e.defaultPrevented || e.repeat || e.ctrlKey || e.metaKey || e.altKey || e.isComposing) return;
  const panel = document.querySelector(PANEL);
  // the panel's own keys work anywhere in it that is no field and no open list
  if (typing(e.target as Element | null) && (e.target as Element).closest(TYPING) !== panel) return;
  const name = keyOf(e);
  if (taken(name, e.target as Element | null)) return;
  const key = (panel ? inPanel.peek() : keysNow()).find((k) => !k.chord && k.key === name);
  if (!key) return;
  // or "/" would open the browser's own search, and the letter land in the field
  e.preventDefault();
  key.run();
}

/** useShortcuts listens for the shortcuts while the frame is up. */
export function useShortcuts() {
  useEffect(() => {
    // one of its own, because a frame that leaves is cleaned up after the next one is in
    const on = (e: KeyboardEvent) => onKey(e);
    document.addEventListener("keydown", on);
    return () => document.removeEventListener("keydown", on);
  }, []);
}
