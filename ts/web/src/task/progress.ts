import type { Progress } from "../../../gen/f10/v1/board_pb";

/** The steps of a task's road, in order, as the board names them. */
export const STEPS = ["idea", "planned", "built", "reviewed", "ready", "done"];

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
    case "agent":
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
      return "Agent";
    case "wait":
      return p.mover === "blocked" ? "Blocked" : p.who || "Someone";
    default:
      return "";
  }
}

/** stepText is the step with its round and part: "Reviewed, round 2, part 2". */
export function stepText(p: Progress): string {
  const out = [cap(p.step) + (p.guessed ? "?" : "")];
  if (p.round > 1) out.push(`round ${p.round}`);
  if (p.part > 1) out.push(`part ${p.part}`);
  return out.join(", ");
}

/** stepLabel is the strip of steps as one sentence, with what its colour and its question mark say. */
export function stepLabel(p: Progress, mine = false): string {
  const out = [stepText(p).replace("?", ""), `step ${STEPS.indexOf(p.step) + 1} of ${STEPS.length}`];
  if (p.guessed) out.push("not compared with the request's latest commit");
  switch (sideOf(p, mine)) {
    case "you":
      out.push("your move");
      break;
    case "agent":
      out.push("an agent's move");
      break;
    case "wait":
      out.push(p.mover === "blocked" ? "blocked" : `${p.who || "someone"}'s move`);
  }
  return out.join(", ");
}
