import type { Setting, SettingsPace } from "../../../gen/f10/v1/projects_pb";
import { originWords } from "./model";
import { Value } from "./SettingRow";
import "./settings.css";

/** Change is one step a pace touches: skipped, or tuned with the value as `f10 config` prints it. */
function Change({ s }: { s: Setting }) {
  return (
    <li data-change={s.key}>
      <span>{!s.withheld && s.value === "off" ? <>Skips {s.key}</> : <>{s.key}: <Value s={s} /></>}</span>
      <small class="f-muted">{originWords(s.origin)}</small>
    </li>
  );
}

/** PaceCard says what a pace changes in the flow it runs. */
export function PaceCard({ pace }: { pace: SettingsPace }) {
  return (
    <section class="f-pace" data-pace={pace.name}>
      <h4>
        {pace.name}
        {pace.default && <span class="f-muted"> taken when a run names none</span>}
      </h4>
      {pace.changes.length === 0 ? (
        <p>
          Changes nothing: every flow runs as written. <small class="f-muted">{originWords(pace.origin)}</small>
        </p>
      ) : (
        <ul>
          {pace.changes.map((s) => (
            <Change key={s.key} s={s} />
          ))}
        </ul>
      )}
    </section>
  );
}
