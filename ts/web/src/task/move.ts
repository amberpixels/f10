import { CardActionKind, type TaskCard } from "../../../gen/f10/v1/artifacts_pb";
import type { Progress } from "../../../gen/f10/v1/board_pb";
import { keyOf, type TaskKey, verbOf } from "./action";
import { type Side, sideOf } from "./progress";

/** What the caller's token may do from the panel. */
export interface Allowed {
  finish: boolean;
  start: boolean;
  resume: boolean;
  forward: boolean;
}

/** The task's own page counts a move that names nobody as the reader's, as Now does. */
export const pageSide = (p?: Progress): Side => sideOf(p, true);

/**
 * splitMove is a move as its heading and its reason: "review it again: 1
 * commit after the review" is "review it again" and "1 commit after the
 * review". A colon inside a step's name, such as review:local, splits nothing.
 */
export function splitMove(move: string): { what: string; why: string } {
  const at = move.indexOf(": ");
  return at < 0 ? { what: move, why: "" } : { what: move.slice(0, at), why: move.slice(at + 2) };
}

/** asksYou says the move is an agent's question, whether or not the question itself is here. */
export const asksYou = (p?: Progress) => p?.move === "answer the question";

/** waitsInPane says the task's agent waits for a person in its own pane. It would take whatever is sent to it as the answer. */
export const waitsInPane = (p?: Progress) => !!p?.agentWait;

/** isReview says the move is to review the open request. The board gives no command for it once new commits came after a review. */
export function isReview(card?: TaskCard | null): boolean {
  const pr = card?.pr;
  const open = !!pr?.url && !pr.draft && (!pr.state || pr.state.toLowerCase() === "open");
  return open && /^review it\b/.test(card?.progress?.move ?? "");
}

export interface Keys {
  /** The keys, the one to press first at the front. */
  keys: TaskKey[];
  /** The review key, unset where no agent is here to send it to. */
  review?: TaskKey;
  /** The request is what to open: there is no key for the move, or no agent here to send it to. */
  openPr: string;
  /** Only a person merges in this project, and not from here. */
  byHand: boolean;
}

/**
 * keysOf is what the page offers for a card. With asking, an agent waits for
 * an answer and would take any command as one, so nothing is sent to it.
 * here says a run or a branch of the task is on this machine, undefined
 * while that is being read. The card's own word for an agent comes before it.
 */
export function keysOf(card: TaskCard, may: Allowed, o: { asking: boolean; here?: boolean }): Keys {
  // f10 works on it: nothing is asked of a person, and a key would cut across that
  if (card.progress?.mover === "daemon") return { keys: [], openPr: "", byHand: false };
  const side = pageSide(card.progress);
  const task = card.task?.id ?? "";
  const next = card.next?.command ?? "";
  const pr = card.pr;
  const has = (k: CardActionKind) => card.actions.some((a) => a.kind === k);
  const again = /^review it again\b/.test(card.progress?.move ?? "");
  const open = !!pr?.url && (pr.state || "open").toLowerCase() === "open";
  const words = { step: card.progress?.step, open, again };

  const keys: TaskKey[] = [];
  if (has(CardActionKind.RESUME) && may.resume) keys.push({ kind: "resume", label: "Resume", command: `f10 resume ${task}` });

  // an agent at work gets nothing sent over it: the message box is there for that
  const waits = waitsInPane(card.progress);
  const sends = may.forward && !o.asking && !asksYou(card.progress) && !waits && side !== "agent";
  const nobody = card.agentHere === false;
  const settle = card.actions.find((a) => a.kind === CardActionKind.SETTLE)?.command;
  let review: TaskKey | undefined;
  // before the finish, which the board still offers when commits came after a clean review
  if (sends && isReview(card)) {
    review = keyOf(verbOf(next) === "review" ? next : `/f10:review ${task}`, words);
    if (!nobody) keys.push(review!);
  }
  if (has(CardActionKind.FINISH) && may.finish) keys.push(keyOf(`f10 finish ${task}`, words)!);
  if (has(CardActionKind.START) && may.start) keys.push(keyOf(`f10 start ${task}`)!);
  if (sends && !nobody) {
    for (const command of [settle ?? "", next]) {
      const k = keyOf(command, words);
      if (k?.kind === "forward" && !keys.some((x) => x.label === k.label)) keys.push(k);
    }
  }

  const nowhere = !!review && !(card.agentHere ?? o.here ?? true);
  const byHand = has(CardActionKind.OPEN_PR);
  const idle = side === "you" && keys.length === 0 && !o.asking && !asksYou(card.progress) && !waits;
  return {
    keys,
    review: nowhere ? undefined : review,
    openPr: open && (byHand || nowhere || idle) ? (byHand ? "Open PR to merge it" : review ? "Open PR to review it" : "Open PR") : "",
    byHand,
  };
}
