import { duration, money } from "./load";
import { result, resultClass } from "./result";
import type { SetPayload, SetRun } from "./types";

/** The order arms run and print in, as the runner's armOrder. */
const armOrder = ["raw", "native", "f10"];

/**
 * Pick is a checkbox column for choosing runs, as lab picks two to compare.
 * far dims a row that would not pair with what is already picked.
 */
export interface Pick {
  picked: string[];
  onPick: (file: string) => void;
  far: (r: SetRun) => boolean;
}

/**
 * SetPage lists a report set's runs, each linked to its page when it has one.
 * An arms set groups them by arm. link overrides a row's address, as lab
 * opens each run in its own view instead of the run's static page.
 */
export function SetPage({ set, link, pick }: { set: SetPayload; link?: (r: SetRun) => string | undefined; pick?: Pick }) {
  const passed = set.runs.filter((r) => r.report.pass && !r.report.void).length;
  const voided = set.runs.filter((r) => r.report.void).length;
  const groups = armGroups(set.runs);
  const leaks = [...new Set(set.runs.map((r) => r.report.isolation).filter((l): l is string => !!l))];
  return (
    <main class="set">
      <header class="head">
        <h1>{set.name}</h1>
        <p>
          {passed}/{set.runs.length} passed
          {voided > 0 && `, ${voided} void`}
        </p>
        {leaks.map((l) => (
          <p key={l} class="note">
            not isolated: {l}
          </p>
        ))}
      </header>
      <table>
        <thead>
          <tr>
            {pick && <th />}
            <th>run</th>
            <th>profile</th>
            <th>result</th>
            <th>checks</th>
            <th>cost</th>
            <th>time</th>
          </tr>
        </thead>
        {groups.map(([arm, runs]) => (
          <tbody key={arm}>
            {arm && (
              <tr class="arm">
                <th colSpan={pick ? 7 : 6}>{arm}</th>
              </tr>
            )}
            {runs.map((r) => (
              <Row key={r.file} r={r} href={link ? link(r) : r.page} pick={pick} />
            ))}
          </tbody>
        ))}
      </table>
    </main>
  );
}

/** armGroups puts the runs in one group per arm, in run order. A set with no arms is one unnamed group. */
function armGroups(runs: SetRun[]): [string, SetRun[]][] {
  if (!runs.some((r) => r.report.arm)) return [["", runs]];
  const arms = [...new Set(runs.map((r) => r.report.arm ?? ""))];
  arms.sort((a, b) => rank(a) - rank(b));
  return arms.map((a) => [a, runs.filter((r) => (r.report.arm ?? "") === a)]);
}

function rank(arm: string): number {
  const i = armOrder.indexOf(arm);
  return i < 0 ? armOrder.length : i;
}

function Row({ r, href, pick }: { r: SetRun; href?: string; pick?: Pick }) {
  const name =
    r.report.scenario + (r.report.repeat ? ` #${r.report.repeat}` : "");
  return (
    <tr class={pick?.far(r) ? "far" : undefined}>
      {pick && (
        <td>
          <input
            type="checkbox"
            checked={pick.picked.includes(r.file)}
            onChange={() => pick.onPick(r.file)}
            aria-label={`pick ${name} to compare`}
          />
        </td>
      )}
      <td>{href ? <a href={href}>{name}</a> : name}</td>
      <td>{r.report.agent || "default"}</td>
      <td class={resultClass(r.report)} title={r.report.void}>
        {result(r.report)}
      </td>
      <td class="marks">
        {(r.report.checks ?? []).map((c) => (
          <span
            key={c.name}
            class={c.pass ? "ok" : "bad"}
            title={c.detail || c.name}
          >
            {c.pass ? "✓" : "✗"} {c.name}
          </span>
        ))}
        {r.report.error && <span class="bad">error: {r.report.error}</span>}
      </td>
      <td>{money(r.report.cost_usd)}</td>
      <td>{duration(r.report.duration_ms)}</td>
    </tr>
  );
}
