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

/**
 * Runs lists a set's runs. The summary is the eval report as the folder
 * holds it, so every field is read as optional.
 */
export function Runs({ runs }: { runs: RunInfo[] }) {
  return (
    <main class="runs" onClick={onLink}>
      <h1>{runs.length} runs</h1>
      <table>
        <thead>
          <tr>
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
              <tr key={r.id}>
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
