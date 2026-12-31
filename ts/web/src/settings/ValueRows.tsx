import type { Setting } from "../../../gen/f10/v1/projects_pb";
import { originWords } from "./model";
import "./settings.css";

/** ELSEWHERE stands for a value another device does not get. */
export const ELSEWHERE = "Shown only on the computer f10 runs on";

/** Value is a setting's value, or that it stays on f10's machine. */
export function Value({ s }: { s: Pick<Setting, "value" | "withheld"> }) {
  if (s.withheld) return <span class="f-muted">{ELSEWHERE}</span>;
  return s.value ? <span class="value">{s.value}</span> : <span class="f-muted">Nothing written</span>;
}

/** ValueRows is settings to read: the name in the file, the value and where it is written. */
export function ValueRows({ rows }: { rows: Setting[] }) {
  return (
    <ul class="f-setvalues">
      {rows.map((s) => (
        <li key={s.key} data-value={s.key}>
          <div class="name">
            <b>{s.key || "Headings of its own"}</b>
            {s.count > 0 && <span class="f-muted"> {s.count}</span>}
          </div>
          <div class="what">
            <Value s={s} />
            {s.overridden && <p>This project sets its own, which wins here.</p>}
          </div>
          <span class="origin" title={s.origin?.file || undefined}>
            {originWords(s.origin)}
          </span>
        </li>
      ))}
    </ul>
  );
}
