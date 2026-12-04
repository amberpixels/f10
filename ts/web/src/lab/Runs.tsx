import { useState } from "preact/hooks";

import { href, onLink } from "../router";
import { SetPage } from "../report/SetPage";
import type { Report, SetRun } from "../report/types";
import type { RunInfo } from "./api";

/** report is a run's summary when it is an eval report, which names its scenario. */
function report(r: RunInfo): Report | undefined {
  const s = r.summary;
  return s && typeof s.scenario === "string" ? (s as unknown as Report) : undefined;
}

/** pick adds a run to the picked pair, dropping the oldest past two, or takes it out again. */
export function pick(picked: string[], id: string): string[] {
  if (picked.includes(id)) return picked.filter((p) => p !== id);
  return [...picked, id].slice(-2);
}

/**
 * pairProblem is why two runs cannot be compared, from what their summaries
 * say, or undefined when they say nothing against it. A run with no scenario
 * named leaves that part to the server, which compares the trees.
 */
export function pairProblem(a: RunInfo, b: RunInfo): string | undefined {
  const sa = text(a, "scenario");
  const sb = text(b, "scenario");
  if (sa && sb && sa !== sb) return "different scenarios";
  if (text(a, "arm") !== text(b, "arm")) return "different arms";
  return undefined;
}

/** text is one string field of a run's summary, empty when it has none. */
function text(r: RunInfo, key: string): string {
  const v = r.summary?.[key];
  return typeof v === "string" ? v : "";
}

/**
 * Runs lists a set's runs with eval's own set page, each row opening the run
 * in lab. A run whose summary is no eval report gets a plain row under it.
 * Picking two eval runs of one scenario offers to compare them.
 */
export function Runs({ runs }: { runs: RunInfo[] }) {
  const [picked, setPicked] = useState<string[]>([]);
  const info = (id: string) => runs.find((r) => r.id === id)!;
  const first = picked[0] === undefined ? undefined : info(picked[0]);
  const problem = picked.length === 2 ? pairProblem(info(picked[0]), info(picked[1])) : undefined;
  const evals: SetRun[] = [];
  const others: RunInfo[] = [];
  for (const r of runs) {
    const rep = report(r);
    if (rep) evals.push({ file: r.id, report: rep });
    else others.push(r);
  }
  return (
    <div class="runs" onClick={onLink}>
      {evals.length > 1 && (
        <p class="pair">
          {picked.length < 2 ? (
            <span class="hint">Pick two runs of one scenario to compare them.</span>
          ) : problem ? (
            <button type="button" disabled title="Only runs of one scenario and arm start from the same tree">
              compare: {problem}
            </button>
          ) : (
            <a class="button" href={href("/", { run: picked[0], vs: picked[1] })}>
              compare {picked[0]} against {picked[1]}
            </a>
          )}
        </p>
      )}
      {evals.length > 0 && (
        <SetPage
          set={{ name: `${runs.length} runs`, runs: evals }}
          link={(r) => href("/", { run: r.file })}
          pick={
            evals.length > 1
              ? {
                  picked,
                  onPick: (id) => setPicked((p) => pick(p, id)),
                  far: (r) => !!first && first.id !== r.file && !!pairProblem(first, info(r.file)),
                }
              : undefined
          }
        />
      )}
      {others.length > 0 && (
        <ul class="others">
          {others.map((r) => (
            <li key={r.id}>
              <a href={href("/", { run: r.id })}>{r.title || r.id}</a>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
