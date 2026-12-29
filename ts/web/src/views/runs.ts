import { PhaseStatus, type RunStatus } from "../../../gen/f10/v1/runs_pb";

export type RunState = "waiting" | "running" | "stopped" | "done";

/** taskOf is the task a run holds, "" for a session run with none. */
export function taskOf(s: RunStatus): string {
  return s.run?.task || s.shipment?.task || "";
}

/**
 * runState is where a run stands. A halt mirrors state.Stopped in the CLI:
 * a failed, partial or blocked phase, else a note or a wait.
 */
export function runState(s: RunStatus): RunState {
  const r = s.run;
  if (!r) return "done";
  if (r.ask) return "waiting";
  const phases = [r.capture, r.plan, r.ship];
  const halted = [PhaseStatus.FAILED, PhaseStatus.PARTIAL, PhaseStatus.BLOCKED];
  if (phases.some((p) => halted.includes(p)) || r.note || r.wait) return "stopped";
  if (phases.some((p) => p === PhaseStatus.RUNNING)) return "running";
  const left = phases.filter((p) => p !== PhaseStatus.UPCOMING && p !== PhaseStatus.UNSPECIFIED);
  return left.length === 0 ? "running" : "done";
}
