import { timestampDate } from "@bufbuild/protobuf/wkt";

import type { Progress } from "../../../gen/f10/v1/board_pb";

/** The steps of a task's road, in order, as the board names them. */
export const STEPS = ["idea", "planned", "built", "reviewed", "ready", "done"];

/** What a step is called before the task comes to it. */
const AHEAD: Partial<Record<string, string>> = { planned: "Plan", built: "Build", reviewed: "Review" };

/** aheadText is a step still to come, and overText one the task has passed. */
export const aheadText = (step: string) => AHEAD[step] ?? cap(step);
export const overText = (step: string) => cap(step);

/** Whose move it is: the reader's, an agent's, anyone or anything else's, or none owed. */
export type Side = "you" | "agent" | "wait" | "none";

export const cap = (s: string) => (s ? s[0].toUpperCase() + s.slice(1) : "");

/**
 * sideOf reads whose move it is. The server says when the person is the
 * reader, on anyone's row. mine, a row of the reader's, counts only for a
 * move that names nobody, so a teammate's approval stays the teammate's.
 */
export function sideOf(p?: Progress, mine = false): Side {
  switch (p?.mover) {
    case "person":
      return p.viewer || (mine && !p.who) ? "you" : "wait";
    // the daemon works on it by itself, so a person owes as little as to an agent
    case "agent":
    case "daemon":
      return "agent";
    case "blocked":
      return "wait";
    default:
      return "none";
  }
}

/** moverWord is whose move it is in a word, "" where nothing is owed. */
export function moverWord(p: Progress, mine = false): string {
  switch (sideOf(p, mine)) {
    case "you":
      return "You";
    case "agent":
      return p.mover === "daemon" ? "f10" : "Agent";
    case "wait":
      return p.mover === "blocked" ? "Blocked" : p.who || "Someone";
    default:
      return "";
  }
}

/** ageOf is how long the step the move names has run, such as "2m", "" for a move nobody timed. */
export function ageOf(p: Progress, now = Date.now()): string {
  if (!p.since) return "";
  const s = Math.max(0, Math.round((now - timestampDate(p.since).getTime()) / 1000));
  if (s < 60) return `${s}s`;
  if (s < 3600) return `${Math.floor(s / 60)}m`;
  if (s < 86400) return `${Math.floor(s / 3600)}h`;
  return `${Math.floor(s / 86400)}d`;
}

/** isSlow says that the step takes longer than such steps do. */
export const isSlow = (p: Progress, now = Date.now()) => !!p.slowAt && now >= timestampDate(p.slowAt).getTime();

/** stepText is what is true now of the step, with its round and part: "In review, round 2, part 2". */
export function stepText(p: Progress): string {
  const out = [(p.word || cap(p.step)) + (p.guessed ? "?" : "")];
  if (p.round > 1) out.push(`round ${p.round}`);
  if (p.part > 1) out.push(`part ${p.part}`);
  return out.join(", ");
}

/** stepLabel is the strip of steps as one sentence, with what its colour and its question mark say. It counts stages, because a step is counted in the run's flow. */
export function stepLabel(p: Progress, mine = false): string {
  const out = [stepText(p).replace("?", ""), `stage ${STEPS.indexOf(p.step) + 1} of ${STEPS.length}`];
  if (p.guessed) out.push("not compared with the request's latest commit");
  switch (sideOf(p, mine)) {
    case "you":
      out.push("your move");
      break;
    case "agent":
      out.push(p.mover === "daemon" ? "f10 works on it" : "an agent's move");
      break;
    case "wait":
      out.push(p.mover === "blocked" ? "blocked" : `${p.who || "someone"}'s move`);
  }
  return out.join(", ");
}
