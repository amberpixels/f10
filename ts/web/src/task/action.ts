import { STEPS } from "./progress";

/** What a key does. forward sends a command to the task's agent. */
export type KeyKind = "resume" | "finish" | "start" | "forward";

/** A TaskKey is one thing to do with a task: its words, and the command it runs. */
export interface TaskKey {
  kind: KeyKind;
  label: string;
  command: string;
}

/** verbOf is what a next command does: "resolve" of "/f10:resolve FT-2 ci", "finish" of "f10 finish FT-2". Its prefix differs by edition. */
export function verbOf(command = ""): string {
  return /^(?:\/[\w-]+:|[\w-]+ )([a-z]+)/.exec(command.trim())?.[1] ?? "";
}

/**
 * keyOf is the key of a task's next command, the same on every page. It is
 * undefined for a command that only looks, such as a status.
 */
export function keyOf(command: string, o: { step?: string; open?: boolean; again?: boolean } = {}): TaskKey | undefined {
  const key = (kind: KeyKind, label: string) => ({ kind, label, command });
  switch (verbOf(command)) {
    case "finish":
      return key("finish", finishLabel(o));
    case "start":
      return key("start", "Start");
    case "review":
      return key("forward", o.again ? "Review again" : "Review");
    case "resolve":
      return key("forward", "Let agent fix it");
    case "ship":
      return key("forward", "Go on with the build");
    case "plan":
      return key("forward", "Plan it again");
    default:
      return undefined;
  }
}

function finishLabel({ step, open }: { step?: string; open?: boolean }): string {
  if (step === STEPS[STEPS.length - 1]) return "Clean up";
  return open ? "Merge and finish" : "Finish";
}
