import { timestampMs } from "@bufbuild/protobuf/wkt";
import { useEffect, useRef, useState } from "preact/hooks";

import { type ExplainRun, ExplainState } from "../../../gen/f10/v1/explains_pb";
import { message, P } from "../api";
import { clockTime } from "../format";
import { caller, can } from "../session";
import { api, explainsChanged } from "../store";

export const isRunning = (r: ExplainRun) => r.state === ExplainState.RUNNING;

/** ranOut says a run ended with nothing to show for it, and was not stopped by a person. */
export const ranOut = (r: ExplainRun) => r.state === ExplainState.FAILED || r.state === ExplainState.INTERRUPTED;

/** How often a running explain is asked about, for a token with no event stream. */
export const POLL_MS = 5000;

export type ExplainRuns = { runs: ExplainRun[] | null; error: string; again: () => Promise<void> };

/** useExplainRuns is the project's runs, or the one named, read again as they change here or on another device. */
export function useExplainRuns(project: string, run = ""): ExplainRuns {
  const [got, setGot] = useState<{ runs: ExplainRun[] | null; error: string }>({ runs: null, error: "" });
  const allowed = can(caller.value, P.explainRuns);
  const asked = useRef(0);
  const again = async () => {
    if (!allowed || !project) return;
    const mine = ++asked.current;
    try {
      const { runs } = await api.explains.listExplainRuns({ project, run });
      if (mine === asked.current) setGot({ runs, error: "" });
    } catch (e) {
      // what was read stays: one failed read ends no run
      if (mine === asked.current) setGot((was) => ({ runs: was.runs, error: message(e) }));
    }
  };
  const read = useRef(again);
  read.current = again;

  const changed = explainsChanged.value;
  useEffect(() => void read.current(), [project, run, changed]);
  useEffect(() => {
    const seen = () => document.visibilityState === "visible" && void read.current();
    document.addEventListener("visibilitychange", seen);
    return () => {
      asked.current++;
      document.removeEventListener("visibilitychange", seen);
    };
  }, []);
  const running = !!got.runs?.some(isRunning);
  useEffect(() => {
    if (!running) return;
    const t = setInterval(() => document.visibilityState === "visible" && void read.current(), POLL_MS);
    return () => clearInterval(t);
  }, [running]);
  return { ...got, again };
}

const DAY_MS = 86_400_000;

/** shownRuns is what a list of explains adds above the saved ones: what runs now, and what failed in the last day. */
export function shownRuns(runs: ExplainRun[] | null, now = Date.now()): ExplainRun[] {
  return (runs ?? []).filter((r) => !r.question && (isRunning(r) || (ranOut(r) && !!r.ended && now - timestampMs(r.ended) < DAY_MS)));
}

/** lostQuestions is the questions under an explain that failed in the last day and were not asked again since. The runs come newest first. */
export function lostQuestions(runs: ExplainRun[] | null, record: string, now = Date.now()): ExplainRun[] {
  const asked = (runs ?? []).filter((r) => r.record === record && r.question);
  return asked.filter(
    (r, i) =>
      ranOut(r) &&
      !!r.ended &&
      now - timestampMs(r.ended) < DAY_MS &&
      !asked.slice(0, i).some((later) => later.question === r.question && later.beat === r.beat),
  );
}

/** doneCount changes when a run leaves something new to read. */
export const doneCount = (runs: ExplainRun[] | null) => (runs ?? []).filter((r) => r.state === ExplainState.DONE).length;

export const since = (r: ExplainRun) => `since ${clockTime(r.started)}`;

/** endWords says how a run that saved nothing ended. */
export function endWords(r: ExplainRun): string {
  if (r.state === ExplainState.STOPPED) return "It was stopped, and nothing was saved";
  const reason = r.reason.charAt(0).toUpperCase() + r.reason.slice(1);
  return `${reason || "It failed"}. Nothing was saved`;
}
