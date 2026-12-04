import { href, onLink } from "../router";
import { SetPage } from "../report/SetPage";
import type { Report, SetRun } from "../report/types";
import type { RunInfo } from "./api";

/** report is a run's summary when it is an eval report, which names its scenario. */
function report(r: RunInfo): Report | undefined {
  const s = r.summary;
  return s && typeof s.scenario === "string" ? (s as unknown as Report) : undefined;
}

/**
 * Runs lists a set's runs with eval's own set page, each row opening the run
 * in lab. A run whose summary is no eval report gets a plain row under it.
 */
export function Runs({ runs }: { runs: RunInfo[] }) {
  const evals: SetRun[] = [];
  const others: RunInfo[] = [];
  for (const r of runs) {
    const rep = report(r);
    if (rep) evals.push({ file: r.id, report: rep });
    else others.push(r);
  }
  return (
    <div class="runs" onClick={onLink}>
      {evals.length > 0 && (
        <SetPage set={{ name: `${runs.length} runs`, runs: evals }} link={(r) => href("/", { run: r.file })} />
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
