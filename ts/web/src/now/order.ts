import type { DayTask } from "../../../gen/f10/v1/day_pb";
import { planned, taskId } from "../day";
import type { Listing } from "./read";
import { cap, moverWord, type Side, sideOf } from "../task/progress";

/** How big a task is, never how long it takes. */
export type Size = "S" | "M" | "L" | "XL";

/** What the API's words for a size are drawn as. */
const DRAWN: Record<string, Size> = { small: "S", medium: "M", large: "L", "very large": "XL" };

const SIZE_WORDS: Record<Size, string> = { S: "Small", M: "Medium", L: "Large", XL: "Very large" };

/** An Item is a task as both views of the merge order draw it. */
export type Item = {
  id: string;
  task: DayTask;
  /** n is its place among the open tasks, from 1. */
  n: number;
  size: Size;
  /** The size is known, and not the medium that stands in for it. */
  known: boolean;
  side: Side;
  next: boolean;
};

/** sizeOf is a task's size, the one place it is read. One not known is drawn as medium. */
export function sizeOf(t: { size: string }): { size: Size; known: boolean } {
  const size = DRAWN[t.size];
  return { size: size ?? "M", known: !!size };
}

/** itemsOf is the planned tasks in merge order. One closed without a merge has no place in it. */
export function itemsOf(listing: Pick<Listing, "tasks" | "next">): Item[] {
  return listing.tasks.filter(planned).map((task, i) => ({
    id: taskId(task),
    task,
    n: i + 1,
    ...sizeOf(task),
    side: sideOf(task.progress, true),
    next: taskId(task) === listing.next,
  }));
}

export const sizeWords = (x: Pick<Item, "size" | "known">) => (x.known ? SIZE_WORDS[x.size] : "Size not known");

/** moveWords is whose move it is and what it is, as plain text. */
export function moveWords(t: DayTask): string {
  const p = t.progress;
  const who = p ? moverWord(p, true) : "";
  if (!who) return cap(p?.move ?? "") || "No move known";
  return p?.move ? `${who}: ${p.move}` : who;
}

/** The most small tasks that stand together, in a stop or in a column. */
const TOGETHER = 3;

/** Past this many stops every task shows its short name. */
const FULL_STOPS = 9;

/** stopsOf is the stops of the line, small neighbours sharing one. brief says that no title is drawn whole. */
export function stopsOf(items: Item[]): { stops: Item[][]; brief: boolean } {
  const stops: Item[][] = [];
  for (const x of items) {
    const last = stops.at(-1);
    if (x.size === "S" && last?.[0].size === "S" && last.length < TOGETHER) last.push(x);
    else stops.push([x]);
  }
  return { stops, brief: stops.length > FULL_STOPS };
}

/** A Step is tasks that can merge in any order once the step before has. */
export type Step = { name: string; items: Item[] };

function list(ns: number[]): string {
  const sorted = [...ns].sort((a, b) => a - b).map(String);
  return sorted.length < 2 ? sorted.join() : `${sorted.slice(0, -1).join(", ")} and ${sorted.at(-1)}`;
}

/**
 * stepsOf splits the tasks, in their order, wherever a task has to wait. A step
 * starts at a task that waits for one in the step before. One that ships
 * alone has a step of its own, and so has one that a hand order or a circle
 * puts before what it waits for.
 */
export function stepsOf(items: Item[]): Step[] {
  type Open = { items: Item[]; alone: boolean; ahead: number[]; then: boolean; before: Item[]; after: Set<number> };
  const steps: Open[] = [];
  for (const x of items) {
    const waits = new Set(x.task.after.map((a) => a.id.toUpperCase()));
    waits.delete(x.id.toUpperCase());
    const among = (list: Item[]) => list.filter((o) => waits.has(o.id.toUpperCase())).map((o) => o.n);

    const ahead = among(items.slice(x.n));
    const last = steps.at(-1);
    const shut = !!last && (last.alone || last.ahead.length > 0);
    let step = last;
    if (!step || shut || x.task.alone || ahead.length > 0 || among(step.items).length > 0) {
      step = { items: [], alone: x.task.alone, ahead, then: shut, before: last?.items ?? [], after: new Set() };
      steps.push(step);
    }
    step.items.push(x);
    for (const n of among(step.before)) step.after.add(n);
  }
  return steps.map((s) => ({ items: s.items, name: nameOf(s, s.items.length > 1) }));
}

function nameOf(s: { alone: boolean; ahead: number[]; then: boolean; after: Set<number> }, several: boolean): string {
  if (s.alone) return "Ships alone";
  if (s.ahead.length > 0) return `Waits for ${list(s.ahead)}`;
  if (s.after.size > 0) return `After ${list([...s.after])}`;
  if (s.then) return several ? "Then, together" : "Then";
  return several ? "Can go together" : "First";
}

/** A Column is blocks on top of each other. A wide one, for a very large task, counts as two. */
export type Column = { wide: boolean; items: Item[] };

const FULL_COLUMN = 6;
const HEIGHT: Record<Size, number> = { S: FULL_COLUMN / TOGETHER, M: FULL_COLUMN / 2, L: FULL_COLUMN, XL: FULL_COLUMN };

/** drawnAs is the size a block is drawn in: where it is tight a medium one is small. */
export const drawnAs = (x: Item, tight: boolean): Size => (tight && x.size === "M" ? "S" : x.size);

/** columnsOf packs a step into columns, in order: three small ones, two medium or one large. */
export function columnsOf(items: Item[], tight = false): Column[] {
  const out: Column[] = [];
  let left = 0;
  for (const x of items) {
    const size = drawnAs(x, tight);
    if (HEIGHT[size] > left) {
      out.push({ wide: size === "XL", items: [] });
      left = FULL_COLUMN;
    }
    out.at(-1)!.items.push(x);
    left -= HEIGHT[size];
  }
  return out;
}

/** widthOf is how many columns' width columns take. */
export const widthOf = (columns: Column[]) => columns.reduce((n, c) => n + (c.wide ? 2 : 1), 0);

/** Past this many columns the blocks are tight. */
const FULL_COLUMNS = 8;

/** isTight says the steps take too much width with every block in its own size. */
export const isTight = (steps: Step[]) => steps.reduce((n, s) => n + widthOf(columnsOf(s.items)), 0) > FULL_COLUMNS;
