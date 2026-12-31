import { useState } from "preact/hooks";

import type { SettingPart } from "../../../gen/f10/v1/projects_pb";
import { Field, Select } from "../kit";
import type { Option } from "../kit/options";
import "../kit/table.css";
import { Wrong } from "./FlowEditor";
import type { Profile } from "./parts";
import "./settings.css";

export type ModelRow = {
  key: string;
  label: string;
  about: string;
  /** What the row's file sets, undefined where it sets nothing. */
  own?: Profile;
  /** What applies without the file's own row, and whose that is. */
  under?: { value: Profile; whose: string };
  /** It is the row every other one follows. */
  first?: boolean;
  wrong?: string[];
};

const ANOTHER = "\0another";

/** Part is one half of a row: the model or the effort. none is what an empty one means there. */
function Part({ part, row, none, value, disabled, onChange }: { part: SettingPart; row: ModelRow; none: string; value: string; disabled?: boolean; onChange: (v: string) => void }) {
  const [typing, setTyping] = useState(false);
  const label = `${part.label} for ${row.label}`;
  const known = part.kind?.choices ?? [];
  const words = new Map(part.words.map((w) => [w.value, w.label]));
  const free = part.kind?.name !== "choice";
  const options: Option[] = [
    { value: "", label: none },
    ...known.map((v) => ({ value: v, label: words.get(v) ?? v })),
    ...(value && !known.includes(value) ? [{ value, label: value }] : []),
    ...(free ? [{ value: ANOTHER, label: "Another" }] : []),
  ];
  return (
    <>
      <Select label={label} hideLabel disabled={disabled} options={options} value={typing ? ANOTHER : value} onChange={(v) => (setTyping(v === ANOTHER), v !== ANOTHER && onChange(v))} />
      {typing && (
        <Field
          label={`${label}, its full name`}
          hideLabel
          mono
          placeholder={part.kind?.example}
          defaultValue={known.includes(value) ? "" : value}
          onCommit={(v) => {
            if (!v.trim()) return;
            setTyping(false);
            onChange(v.trim());
          }}
        />
      )}
    </>
  );
}

/**
 * ModelTable is the model and the effort each step runs on. The first row is
 * for every step, and Same follows it. A row of this file replaces the whole
 * row under it, so changing one half of a borrowed row copies the other.
 */
export function ModelTable(props: { label: string; parts: SettingPart[]; rows: ModelRow[]; disabled?: boolean; onChange: (key: string, own: Profile | undefined) => void }) {
  const { parts, rows, disabled, onChange } = props;
  return (
    <table class="f-table f-models">
      <caption class="f-sr">{props.label}</caption>
      <thead>
        <tr>
          <th scope="col">Step</th>
          {parts.map((p) => (
            <th key={p.name} scope="col">
              {p.label}
            </th>
          ))}
          <th scope="col">
            <span class="f-sr">How it stands</span>
          </th>
        </tr>
      </thead>
      <tbody>
        {rows.map((r) => {
          const now: Profile = r.own ?? r.under?.value ?? {};
          const get = (name: string) => now[name as keyof Profile] ?? "";
          const set = (name: string, v: string) => {
            const { [name as keyof Profile]: _, ...rest } = now;
            const next: Profile = v ? { ...rest, [name]: v } : rest;
            onChange(r.key, next.model || next.effort ? next : undefined);
          };
          return (
            <tr key={r.key} data-model={r.key}>
              <th scope="row">
                <b>{r.label}</b>
                {r.about && <small>{r.about}</small>}
                <Wrong texts={r.wrong ?? []} />
              </th>
              {parts.map((p) => {
                // with the other half empty too, the row goes, and what is under it is back
                const alone = parts.every((o) => o === p || !get(o.name));
                const none = r.under && alone ? r.under.whose : r.first ? "The agent's own" : "Same";
                return (
                  <td key={p.name} data-part={p.name} data-label={p.label}>
                    <Part part={p} row={r} none={none} value={get(p.name)} disabled={disabled} onChange={(v) => set(p.name, v)} />
                  </td>
                );
              })}
              <td class="src">
                {r.own && !disabled ? (
                  <button type="button" class="f-setkey" aria-label={`Reset ${r.label}`} onClick={() => onChange(r.key, undefined)}>
                    Reset
                  </button>
                ) : (
                  !r.own && r.under && <span class="f-muted">{r.under.whose}</span>
                )}
              </td>
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}
