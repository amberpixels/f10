import type { Setting } from "../../../gen/f10/v1/projects_pb";
import { originWords } from "./model";
import "./settings.css";

/** ELSEWHERE stands for a value another device does not get. */
export const ELSEWHERE = "Shown only on the computer f10 runs on";

/** Value is a setting's value, or that it stays on f10's machine. */
export function Value({ s }: { s: Setting }) {
  if (s.withheld) return <span class="f-muted">{ELSEWHERE}</span>;
  return s.value ? <span class="value">{s.value}</span> : <span class="f-muted">Nothing written</span>;
}

/** SettingRow is one setting: its name, what it does, its value and where it is written. */
export function SettingRow({ s }: { s: Setting }) {
  return (
    <li data-setting={s.key}>
      <div class="name">
        <b>{s.key || "Headings of its own"}</b>
        {s.count > 0 && <span class="f-muted"> {s.count}</span>}
        {s.about && <p>{s.about}</p>}
      </div>
      <div class="what">
        <Value s={s} />
        {s.overridden && <p>This project sets its own, which wins here.</p>}
      </div>
      <span class="origin" title={s.origin?.file || undefined}>
        {originWords(s.origin)}
      </span>
    </li>
  );
}

export function SettingRows({ rows }: { rows: Setting[] }) {
  return (
    <ul class="f-settings">
      {rows.map((s) => (
        <SettingRow key={s.key} s={s} />
      ))}
    </ul>
  );
}
