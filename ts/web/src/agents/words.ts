import { type Ask, AnswerSource, type Question } from "../../../gen/agents/v1/asks_pb";
import { PhaseStatus, type RunStatus } from "../../../gen/f10/v1/runs_pb";
import { ago } from "../format";
import { nameOf, taskTitle } from "../store";
import type { Side } from "../task/progress";
import { skillLine, skillTitle } from "../skills";
import type { AgentRow, AgentState } from "./rows";

/** titleOf names what an agent is on: its task, or the main session. "" is a task whose title nobody read. */
export function titleOf(r: AgentRow): string {
  if (r.task) return r.run?.shipment?.title || taskTitle(r.root, r.task);
  if (r.skill) return skillTitle(r.skill);
  return r.main ? `Main session of ${nameOf(r.root)}` : r.label;
}

/** agentName is an agent in a sentence. */
export const agentName = (r: AgentRow) => (r.task ? `the ${r.task} agent` : r.skill ? `the ${r.skill.skill}` : r.main ? "the main session" : r.label);

/** nowOf is what an agent does now, or why it does nothing. */
export function nowOf(r: AgentRow): string {
  if (r.ask) {
    const n = r.ask.questions.length;
    return `Asks you ${n > 1 ? `${n} questions` : "one question"}, ${ago(r.ask.askedAt)}`;
  }
  if (r.skill) return skillLine(r.skill) || "Starting";
  // the host's "blocked", such as a permission prompt, comes as unknown too
  if (r.status === "unknown") return "Does not say what it is doing. It may wait for you in its terminal.";
  const run = r.run?.run;
  if (!r.run || !run) return "No task";
  if (r.status === "working") return r.run.now || "Between the steps of its flow";
  if (run.wait) return `Waits for ${run.wait}`;
  // a run in progress may carry a note too, that its halted batch does not finish it
  if (run.note && !r.run.now) return `Stopped: ${run.note}`;
  if (run.ship === PhaseStatus.DONE) return "Its run is done";
  return r.run.now || (run.plan === PhaseStatus.DONE ? "Planned" : "Waits");
}

const COUNTED: [AgentState, (n: number) => string][] = [
  ["blocked", (n) => (n === 1 ? "asks you something" : "ask you something")],
  ["working", (n) => (n === 1 ? "is working" : "are working")],
  ["done", (n) => (n === 1 ? "is done" : "are done")],
  ["idle", (n) => (n === 1 ? "is idle" : "are idle")],
  ["unknown", (n) => (n === 1 ? "gives no answer" : "give no answer")],
];

/** countLine is what a page's agents do, in one sentence. */
export function countLine(rows: AgentRow[]): string {
  const parts = COUNTED.flatMap(([state, words]) => {
    const n = rows.filter((r) => r.status === state).length;
    return n ? [`${n} ${words(n)}`] : [];
  });
  return parts.length ? `${parts.join(", ")}.` : "";
}

/** One step of a task's flow. kind "now" is a step something is owed on, with side telling whose move it is, and current is the one the run is at. */
export type FlowStep = { name: string; kind: "done" | "now" | "later"; side: Side; word: string; current?: boolean };

function step(name: string, state: string, asking: boolean): FlowStep {
  const now = (word: string, side: Side = "wait"): FlowStep => ({ name, kind: "now", side, word });
  switch (state) {
    case "done":
    case "settled":
      return { name, kind: "done", side: "none", word: "Done" };
    case "skipped":
      return { name, kind: "later", side: "none", word: "Skipped" };
    case "running":
      return asking ? now("Waits for you", "you") : now("Now", "agent");
    case "failed":
    case "partial":
    case "blocked":
      return asking ? now("Waits for you", "you") : now("Stopped");
    case "open":
      return now("Findings are open");
    case "queued":
    case "waiting":
      return now("Waits");
    case "unknown":
      return { name, kind: "later", side: "none", word: "Not known" };
    default:
      return { name, kind: "later", side: "none", word: "" };
  }
}

/** flowOf is the steps of a run's flow, empty for a project that declares none. The server names them, so every page and the terminal agree. */
export function flowOf(s: RunStatus, asking: boolean): FlowStep[] {
  const steps = s.steps.map((x) => step(x.name, x.state, asking));
  // a review the run has passed can still have open findings, so the first step that owes something may not be the run's
  const running = s.steps.findIndex((x) => x.state === "running");
  const at = s.at > 0 ? s.at - 1 : running >= 0 ? running : steps.findIndex((x) => x.kind === "now");
  return steps.map((x, i) => (i === at ? { ...x, current: true } : x));
}

/** runDoes is what a run does, or the step it stopped on, with its place. */
export function runDoes(s: RunStatus): string {
  if (s.now) return s.now[0].toLowerCase() + s.now.slice(1);
  const on = s.at > 0 ? s.steps[s.at - 1] : undefined;
  return on ? `at ${on.name} (${s.at} of ${s.of})` : "";
}

/** placeOf is where a run is in its flow, as the fold over its steps says it. A run that recorded no flow has no count. */
export function placeOf(s: RunStatus, steps: FlowStep[]): string {
  const now = steps.find((x) => x.current);
  if (!now) return `${steps.length} steps`;
  return s.at > 0 ? `step ${s.at} of ${s.of}, ${now.name}` : now.name;
}

const WHERE: Partial<Record<AnswerSource, string>> = {
  [AnswerSource.PANE]: "in the terminal",
  [AnswerSource.ASKS]: "with the inbox command",
  [AnswerSource.SKILL]: "in another session",
  [AnswerSource.DRIVE]: "when its batch was resumed",
  [AnswerSource.API]: "in f10 web",
};

/** answeredWhere is where an ask was answered, "" when nobody answered it or the place is not known. */
export const answeredWhere = (a: Ask) => WHERE[a.answeredBy] ?? "";

/** said is an answered ask's answer as a sentence. A lone answer goes without its number. */
export function said(a: Ask): string {
  if (a.answeredBy === AnswerSource.CANCELLED) return "Closed, its batch was stopped";
  const one = a.questions.length === 1 ? a.answer.replace(/^\s*1\.\s+/, "") : a.answer;
  return `You said: ${one}`;
}

/** firstQuestion is an ask in one line: its first question, and how many more it has. */
export function firstQuestion(a: Ask): string {
  const more = a.questions.length - 1;
  return `${a.questions[0]?.text || a.text}${more > 0 ? ` and ${more} more` : ""}`;
}

/** chosen is the option an answered question got, "" when what was said is none of them. */
export function chosen(q: Question): string {
  const said = q.answer.trim().toLowerCase();
  return said ? (q.options.find((o) => o.trim().toLowerCase() === said) ?? "") : "";
}

/** choice splits an option an agent wrote as "merge now - what happens then" into the choice and its hint. */
export function choice(option: string): { label: string; hint: string } {
  const at = option.indexOf(" - ");
  return at > 0 ? { label: option.slice(0, at), hint: option.slice(at + 3) } : { label: option, hint: "" };
}
