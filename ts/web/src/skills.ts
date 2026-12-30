import { type SkillRun, SkillRunState } from "../../gen/f10/v1/runs_pb";
import { cap } from "./task/progress";

export const AUDIT = "audit";

/** windowWords is an audit's window as its arguments give it. */
export function windowWords(args: string): string {
  if (!args) return "since the last audit";
  return args === "all" ? "everything" : args;
}

/** skillTitle names a started run, such as "Audit, since v1". */
export const skillTitle = (r: Pick<SkillRun, "skill" | "args">) =>
  r.skill === AUDIT ? `Audit, ${windowWords(r.args)}` : [cap(r.skill), r.args].filter(Boolean).join(", ");

/** The parts of an audit, as its agent names them and as it does them. */
const DOING: Record<string, string> = {
  window: "Finding the window",
  map: "Mapping what changed",
  partition: "Splitting the code into areas",
  reviewers: "Reviewers read the code",
  merge: "Checking what they found",
  report: "Writing the report",
  capture: "Making the tasks",
};

/** stepWords is what a run does now, "" before it said so. */
export const stepWords = (r: Pick<SkillRun, "step">) => DOING[r.step] ?? (r.step && `At ${r.step}`);

const WORDS: Record<SkillRunState, [word: string, tone: string]> = {
  [SkillRunState.UNSPECIFIED]: ["Unknown", "f-muted"],
  [SkillRunState.STARTING]: ["Starting", "f-agent"],
  [SkillRunState.WORKING]: ["Working", "f-agent"],
  [SkillRunState.ASKING]: ["Asks you", "f-you"],
  [SkillRunState.REPORTED]: ["Done", "f-ok"],
  [SkillRunState.STOPPED]: ["Stopped", "f-warn"],
  [SkillRunState.UNKNOWN]: ["Unknown", "f-muted"],
};

export const skillState = (r: SkillRun) => WORDS[r.state];

/** skillLine says more than the state's word: what it does, where it stopped, or why nothing can be told. */
export function skillLine(r: SkillRun): string {
  switch (r.state) {
    case SkillRunState.STARTING:
      return "Opening its agent";
    case SkillRunState.STOPPED: {
      const at = stepWords(r);
      const why = cap(r.why || "it stopped");
      return at ? `${why}. It was at: ${at.charAt(0).toLowerCase()}${at.slice(1)}` : why;
    }
    case SkillRunState.UNKNOWN:
      return `Not known how it goes: ${r.why}`;
    case SkillRunState.REPORTED:
      return "Its report is saved";
    default:
      return stepWords(r);
  }
}

/** isOver says a run may be closed. */
export const isOver = (r: SkillRun) => r.state === SkillRunState.REPORTED || r.state === SkillRunState.STOPPED;
