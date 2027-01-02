import { signal } from "@preact/signals";
import { useLayoutEffect, useRef } from "preact/hooks";

import type { Ask } from "../../../gen/agents/v1/asks_pb";
import { message } from "../api";
import { answeredAsks, api, asksError, openAsks, refreshAsks, refreshRuns } from "../store";
import { useUnsent } from "../unsent";
import { answeredWhere } from "./words";

/** A Draft is an answer that was not taken yet, and what became of sending it. */
export type Draft = { ask: Ask; values: Record<number, string>; busy: boolean; error: string };

/**
 * The answers being written, by askKey. They live above the cards, because the
 * daemon closes an ask before it delivers the answer. So a card can go while
 * its own send runs, and come back when the delivery fails.
 */
export const drafts = signal<Map<string, Draft>>(new Map());

/** askKey names one ask. Its id alone names the task, so the task's next question has the same one. */
export const askKey = (a: Ask) => `${a.id} ${a.askedAt?.seconds ?? 0}.${a.askedAt?.nanos ?? 0}`;

/** initialAnswers preselects each question's default, its first option. */
export function initialAnswers(ask: Ask): Record<number, string> {
  const out: Record<number, string> = {};
  for (const q of ask.questions) out[q.n] = q.options[0] ?? "";
  return out;
}

export const draftOf = (ask: Ask): Draft =>
  drafts.value.get(askKey(ask)) ?? { ask, values: initialAnswers(ask), busy: false, error: "" };

function put(ask: Ask, d: Draft | undefined) {
  const next = new Map(drafts.peek());
  if (d) next.set(askKey(ask), d);
  else next.delete(askKey(ask));
  drafts.value = next;
}

/** setAnswer keeps one answer. A draft back at its defaults is none. */
export function setAnswer(ask: Ask, n: number, value: string) {
  const d = draftOf(ask);
  const values = { ...d.values, [n]: value };
  const start = initialAnswers(ask);
  const plain = !d.error && ask.questions.every((q) => values[q.n] === start[q.n]);
  put(ask, plain ? undefined : { ...d, values });
}

/** forget drops a draft. */
export const forget = (ask: Ask) => put(ask, undefined);

const isOpen = (ask: Ask) => !!openAsks.value?.some((a) => askKey(a) === askKey(ask));

/** closedLine says why an ask that left the list no longer takes an answer. */
function closedLine(ask: Ask): string {
  const answered = answeredAsks.value.find((a) => askKey(a) === askKey(ask));
  const where = answered && answeredWhere(answered);
  const how = where ? `It was answered ${where}.` : "The agent no longer waits for this answer.";
  return `${how} Yours was not sent.`;
}

/**
 * sendAnswer answers an ask. It reads the open asks first, because the daemon
 * takes an answer by the task: a later question of that task would get it.
 */
export async function sendAnswer(ask: Ask) {
  const { values } = draftOf(ask);
  put(ask, { ask, values, busy: true, error: "" });
  try {
    if (!(await refreshAsks())) throw new Error(`The open questions could not be read, so nothing was sent: ${asksError.value}`);
    if (!isOpen(ask)) throw new Error(closedLine(ask));
    await api.asks.answerAsk({ id: ask.id, answers: ask.questions.map((q) => ({ n: q.n, value: values[q.n] ?? "" })) });
    await Promise.all([refreshAsks(), refreshRuns()]);
    forget(ask);
  } catch (e) {
    const error = message(e);
    // the answer may be recorded all the same, or the ask answered elsewhere
    await refreshAsks();
    put(ask, { ask, values, busy: false, error });
  }
}

/** Lost is a draft whose ask left the list, with why. */
export type Lost = { ask: Ask; text: string; wrote: string; failed: boolean };

/** lostDrafts is the drafts nobody can send any more, among the asks of() picks. */
export function lostDrafts(of: (a: Ask) => boolean): Lost[] {
  if (!openAsks.value) return [];
  return [...drafts.value.values()]
    .filter((d) => !d.busy && of(d.ask) && !isOpen(d.ask))
    .map(({ ask, values, error }) => ({
      ask,
      text: error || closedLine(ask),
      wrote: ask.questions.flatMap((q) => (q.options.length === 0 && values[q.n]?.trim() ? [values[q.n].trim()] : [])).join("\n"),
      failed: !!error,
    }));
}

/** What on the screen draws asks: a task can lie over a page that does too. By identity and not as a count, because an effect may run twice and be cleaned up once. */
const drawing = new Set<object>();

/** useDrafts belongs to a page that draws asks: leaving it asks about an unsent answer first, and drops it once nothing else draws asks. */
export function useDrafts() {
  useUnsent([...drafts.value.values()].some((d) => !d.busy && isOpen(d.ask)));
  const me = useRef({}).current;
  // in a layout effect, because one that goes at once would be added after it is gone
  useLayoutEffect(() => {
    drawing.add(me);
    return () => {
      drawing.delete(me);
      if (drawing.size > 0) return;
      // one still being sent stays, so that its refusal has somewhere to show
      drafts.value = new Map([...drafts.peek()].filter(([, d]) => d.busy));
    };
  }, []);
}
