import { useState } from "preact/hooks";

import { href, onLink } from "../router";
import { duration, money } from "../report/load";
import type { RunInfo } from "./api";

/** field reads one summary field of the expected type, undefined otherwise. */
function field<T extends "string" | "number" | "boolean">(r: RunInfo, key: string, type: T) {
  const v = r.summary?.[key];
  return (typeof v === type ? v : undefined) as
    | (T extends "string" ? string : T extends "number" ? number : boolean)
    | undefined;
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
  const sa = field(a, "scenario", "string");
  const sb = field(b, "scenario", "string");
  if (sa && sb && sa !== sb) return "different scenarios";
  if ((field(a, "arm", "string") ?? "") !== (field(b, "arm", "string") ?? "")) return "different arms";
  return undefined;
}

/**
 * Runs lists a set's runs. The summary is the eval report as the folder
 * holds it, so every field is read as optional. Picking two runs of one
 * scenario offers to compare them.
 */
export function Runs({ runs }: { runs: RunInfo[] }) {
  const [picked, setPicked] = useState<string[]>([]);
  const info = (id: string) => runs.find((r) => r.id === id)!;
  const first = picked[0] === undefined ? undefined : info(picked[0]);
  const problem = picked.length === 2 ? pairProblem(info(picked[0]), info(picked[1])) : undefined;
  return (
    <main class="runs" onClick={onLink}>
      <h1>{runs.length} runs</h1>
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
      <table>
        <thead>
          <tr>
            <th />
            <th>run</th>
            <th>profile</th>
            <th>result</th>
            <th>cost</th>
            <th>time</th>
          </tr>
        </thead>
        <tbody>
          {runs.map((r) => {
            const pass = field(r, "pass", "boolean");
            const cost = field(r, "cost_usd", "number");
            const ms = field(r, "duration_ms", "number");
            return (
              <tr key={r.id} class={first && first.id !== r.id && pairProblem(first, r) ? "far" : ""}>
                <td>
                  <input
                    type="checkbox"
                    checked={picked.includes(r.id)}
                    onChange={() => setPicked((p) => pick(p, r.id))}
                    aria-label={`pick ${r.title || r.id} to compare`}
                  />
                </td>
                <td>
                  <a href={href("/", { run: r.id })}>{r.title || r.id}</a>
                </td>
                <td>{field(r, "agent", "string") ?? ""}</td>
                <td class={pass === undefined ? "" : pass ? "ok" : "bad"}>
                  {pass === undefined ? "" : pass ? "pass" : "FAIL"}
                </td>
                <td>{cost === undefined ? "" : money(cost)}</td>
                <td>{ms === undefined ? "" : duration(ms)}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </main>
  );
}
