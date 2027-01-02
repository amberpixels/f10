import { type Ask, AnswerSource, type Question } from "../../../gen/agents/v1/asks_pb";
import { type Gate, PhaseStatus, type RunStatus } from "../../../gen/f10/v1/runs_pb";
import { ago } from "../format";
import { nameOf, taskTitle } from "../store";
import { cap, type Side } from "../task/progress";
import { skillLine, skillTitle } from "../skills";
import type { AgentRow, AgentState } from "./rows";

/** The steps of a flow, as a list names them and as an agent does them. */
const STEPS: Record<string, [name: string, doing: string]> = {
  plan: ["Plan", "Planning"],
  implement: ["Build", "Building"],
  review: ["Review", "Reviewing"],
  resolve: ["Settle the findings", "Settling the findings"],
  judge: ["Judge", "Judging the change"],
  cleanup: ["Clean up", "Cleaning up"],
  commit: ["Commit", "Committing"],
  push: ["Push", "Pushing"],
  pr: ["Open the PR", "Opening the PR"],
  ci: ["Fix the checks", "Fixing the checks"],
  catchup: ["Catch up", "Catching up with the base"],
  demo: ["Demo", "Making the demo"],
  handoff: ["Handoff", "Writing the handoff"],
  deploy: ["Deploy", "Deploying"],
  finish: ["Finish", "Finishing"],
};

/** A step's argument, such as review's local, is how it runs and not what it is. */
const bare = (step: string) => step.split(":")[0];

/** titleOf names what an agent is on: its task, or the main session. "" is a task whose title nobody read. */
export function titleOf(r: AgentRow): string {
  if (r.task) return r.run?.shipment?.title || taskTitle(r.root, r.task);
  if (r.skill) return skillTitle(r.skill);
  return r.main ? `Main session of ${nameOf(r.root)}` : r.label;
}

/** agentName is an agent in a sentence. */
export const agentName = (r: AgentRow) => (r.task ? `the ${r.task} agent` : r.skill ? `the ${r.skill.skill}` : r.main ? "the main session" : r.label);

/** doing is the step a run is at, "" for one that is at none. */
function doing(s: RunStatus): string {
  const r = s.run;
  if (r?.ship === PhaseStatus.RUNNING) {
    const label = r.at > 0 ? r.labels[r.at - 1] : "";
    if (label) return `At ${label}`;
    return STEPS[bare(r.leaf)]?.[1] ?? (r.leaf ? `At ${r.leaf}` : "");
  }
  if (r?.plan === PhaseStatus.RUNNING) return "Planning";
  if (r?.capture === PhaseStatus.RUNNING) return "Writing the task";
  return "";
}

/** nowOf is what an agent does now, or why it does nothing. */
export function nowOf(r: AgentRow): string {
  if (r.ask) {
    const n = r.ask.questions.length;
    return `Asks you ${n > 1 ? `${n} questions` : "one question"}, ${ago(r.ask.askedAt)}`;
  }
  if (r.status === "waiting") return `Waits for you in its terminal${r.label && r.label !== r.name ? `, in workspace ${r.label}` : ""}`;
  if (r.skill) return skillLine(r.skill) || "Starting";
  if (r.status === "unknown") return "Does not say what it is doing";
  const run = r.run?.run;
  if (!r.run || !run) return "No task";
  if (r.status === "working") return doing(r.run) || "Between the steps of its flow";
  if (run.wait) return `Waits for ${run.wait}`;
  // a run in progress may carry a note too, that its halted batch does not finish it
  if (run.note && !doing(r.run)) return `Stopped: ${run.note}`;
  if (run.ship === PhaseStatus.DONE) return "Its run is done";
  return doing(r.run) || (run.plan === PhaseStatus.DONE ? "Planned" : "Waits");
}

const COUNTED: [AgentState, (n: number) => string][] = [
  ["blocked", (n) => (n === 1 ? "asks you something" : "ask you something")],
  ["waiting", (n) => (n === 1 ? "waits in its terminal" : "wait in their terminals")],
  ["working", (n) => (n === 1 ? "is working" : "are working")],
  ["done", (n) => (n === 1 ? "is done" : "are done")],
  ["idle", (n) => (n === 1 ? "is idle" : "are idle")],
  ["unknown", (n) => (n === 1 ? "gives no answer" : "give no answer")],
];

/** HELD is why a message to an agent that waits in its terminal is not sent: Enter would answer what it waits on. */
export const HELD = "It waits for you in its terminal, and would take a message as your answer there.";

/** countLine is what a page's agents do, in one sentence. */
export function countLine(rows: AgentRow[]): string {
  const parts = COUNTED.flatMap(([state, words]) => {
    const n = rows.filter((r) => r.status === state).length;
    return n ? [`${n} ${words(n)}`] : [];
  });
  return parts.length ? `${parts.join(", ")}.` : "";
}

/** One step of a task's flow. kind "now" is the step it is at, with side telling whose move it is. */
export type FlowStep = { name: string; kind: "done" | "now" | "later"; side: Side; word: string };

function stepName(g: Gate, again: boolean): string {
  if (g.label) return g.label;
  const step = bare(g.step);
  if (step === "judge" && g.judged) return `Judge the ${g.judged}`;
  if (step === "pr" && again) return "Update the PR";
  return STEPS[step]?.[0] ?? cap(g.step);
}

/** What one state says about a gate of two halves, the most telling first. */
const TELLING = ["running", "failed", "partial", "blocked", "open", "queued", "waiting", "unknown", "upcoming"];

/** stateOf is a gate's state. A review keeps its own in its two halves. */
function stateOf(g: Gate): string {
  if (g.state) return g.state;
  const halves = [g.local, g.remote].flatMap((h) => (h ? [h.state] : []));
  return TELLING.find((s) => halves.includes(s)) ?? "done";
}

const PLAN: Partial<Record<PhaseStatus, string>> = {
  [PhaseStatus.RUNNING]: "running",
  [PhaseStatus.DONE]: "done",
  [PhaseStatus.PRIOR]: "done",
  [PhaseStatus.FAILED]: "failed",
  [PhaseStatus.PARTIAL]: "partial",
  [PhaseStatus.BLOCKED]: "blocked",
  [PhaseStatus.UPCOMING]: "upcoming",
};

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

/** flowOf is the steps of a run's flow, empty for a project that declares none. The gates leave out planning, which the run tells. */
export function flowOf(s: RunStatus, asking: boolean): FlowStep[] {
  if (s.gates.length === 0) return [];
  const out: FlowStep[] = [];
  const plan = PLAN[s.run?.plan ?? PhaseStatus.UNSPECIFIED];
  if (plan) out.push(step("Plan", plan, asking));
  let prs = 0;
  for (const g of s.gates) {
    const again = bare(g.step) === "pr" && prs++ > 0;
    const state = stateOf(g);
    if (state === "not in this flow") continue;
    out.push(step(stepName(g, again), state, asking));
  }
  return out;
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
