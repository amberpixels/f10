import { useState } from "preact/hooks";

import type { SettingPart } from "../../../gen/f10/v1/projects_pb";
import { Field, Segmented, Select } from "../kit";
import { setPart } from "./parts";
import "./settings.css";

type Values = Record<string, unknown>;

const ANOTHER = "\0another";
const like = (p: SettingPart) => (p.kind?.example ? `Such as ${p.kind.example}` : "");

/** Written is a part that takes a few words or a text of its own, such as a port. */
function Written({ p, value, error, disabled, onChange }: { p: SettingPart; value: string; error?: string; disabled?: boolean; onChange: (v: string) => void }) {
  const known = p.kind?.choices ?? [];
  const [typing, setTyping] = useState(!!value && !known.includes(value));
  const options = [{ value: "", label: "None" }, ...known.map((v) => ({ value: v, label: p.words.find((w) => w.value === v)?.label ?? v })), { value: ANOTHER, label: "This one" }];
  return (
    <>
      <Select label={p.label} hint={typing ? undefined : p.about} disabled={disabled} options={options} value={typing ? ANOTHER : value} onChange={(v) => (setTyping(v === ANOTHER), onChange(v === ANOTHER ? "" : v))} />
      {typing && <Field label={`${p.label}, which`} hint={like(p)} error={error} value={value} disabled={disabled} onInput={onChange} />}
      {!typing && error && <p class="f-bad">{error}</p>}
    </>
  );
}

/** PartsForm is a value of several parts, a control for each by what it holds. A part with no control is named and kept. */
export function PartsForm(props: { parts: SettingPart[]; value: Values; wrong?: ReadonlyMap<string, string[]>; disabled?: boolean; onChange: (v: Values) => void }) {
  const { parts, value, wrong, disabled, onChange } = props;
  const text = (p: SettingPart) => (typeof value[p.name] === "string" ? (value[p.name] as string) : "");
  const kept = parts.filter((p) => p.noControl && value[p.name] !== undefined);
  return (
    <div class="f-partsform">
      {parts
        .filter((p) => !p.noControl && (!p.needs || value[p.needs] === p.needsValue))
        .map((p) => {
          const set = (v: string) => onChange(setPart(parts, value, p.name, v));
          const error = wrong?.get(p.name)?.join(" ");
          const choices = p.kind?.choices ?? [];
          const same = { error, disabled, value: text(p) };
          return (
            <div key={p.name} data-part={p.name} class={p.kind?.name === "command" ? "wide" : undefined}>
              {p.kind?.name === "choice" ? (
                <>
                  <span class="name">{p.label}</span>
                  {/* the first one is what applies with none written */}
                  <Segmented label={p.label} options={choices.map((v) => ({ value: v, label: p.words.find((w) => w.value === v)?.label ?? v }))} value={text(p) || choices[0]} disabled={disabled} onChange={(v) => set(v === choices[0] ? "" : v)} />
                  {error && <p class="f-bad">{error}</p>}
                </>
              ) : choices.length > 0 ? (
                <Written p={p} {...same} onChange={set} />
              ) : (
                <Field
                  label={p.label}
                  hint={[p.about, like(p)].filter(Boolean).join(" ")}
                  mono={p.kind?.name === "command"}
                  inputMode={p.kind?.name === "number" ? "numeric" : undefined}
                  {...same}
                  onInput={set}
                />
              )}
            </div>
          );
        })}
      {kept.length > 0 && (
        <p class="f-muted wide">
          Kept as {kept.length === 1 ? "it is" : "they are"} in the file: {kept.map((p) => p.label.toLowerCase()).join(", ")}.
        </p>
      )}
    </div>
  );
}
