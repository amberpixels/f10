import { browser, keyOf, store, stored } from "./store";

export type Opened = { id: string; title: string };

const KEY = "f10.opened";
/** One more than the finder needs, because it leaves out the task that is up. */
const MOST = 9;

function read(): Record<string, Opened[]> {
  try {
    const all: unknown = JSON.parse(stored(browser, KEY) || "{}");
    if (all && typeof all === "object") return all as Record<string, Opened[]>;
  } catch {
    // written by hand, or cut
  }
  return {};
}

/** openedLast is the tasks of root's project whose page was opened last in this browser, the newest first. */
export function openedLast(root: string): Opened[] {
  const list = read()[keyOf(root)];
  return Array.isArray(list) ? list.filter((t) => typeof t?.id === "string" && typeof t.title === "string") : [];
}

/** noteOpened keeps a task as opened. With front unset one already kept only gets its new title. */
export function noteOpened(root: string, { id, title }: Opened, front: boolean) {
  const was = openedLast(root);
  const same = (t: Opened) => t.id.toUpperCase() === id.toUpperCase();
  const list = front ? [{ id, title }, ...was.filter((t) => !same(t))].slice(0, MOST) : was.map((t) => (same(t) ? { id, title } : t));
  if (JSON.stringify(list) !== JSON.stringify(was)) store(browser, KEY, JSON.stringify({ ...read(), [keyOf(root)]: list }));
}

export function forgetOpened() {
  try {
    browser().removeItem(KEY);
  } catch {
    // nothing was kept
  }
}
