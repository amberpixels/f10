import { useId, useLayoutEffect, useRef, useState } from "preact/hooks";

import type { SettingFlowStep } from "../../../gen/f10/v1/projects_pb";
import { Button, Checkbox, Field, Icon, Menu, OptionGroup } from "../kit";
import { argWords, keyed, placeFor, stepLabel, stepOf, type StepPart } from "./parts";
import "./settings.css";

/** Wrong is what is wrong at one place, in the daemon's words. */
export function Wrong({ id, texts }: { id?: string; texts: string[] }) {
  if (texts.length === 0) return null;
  return (
    <div id={id} class="f-wrong">
      {texts.map((t) => (
        <p key={t} class="f-bad">
          <Icon name="cross" size={14} />
          <span>{t}</span>
        </p>
      ))}
    </div>
  );
}

const NONE = "";
const ADD = ".add button";

/** Options is what a step's argument can be. One the step does not list is written out and kept. */
function Options({ s, x, disabled, onChange }: { s?: SettingFlowStep; x: StepPart; disabled?: boolean; onChange: (arg: string) => void }) {
  const arg = x.arg ?? NONE;
  const known = s?.args.map((a) => a.value) ?? [];
  const values = s?.several ? arg.split(",").filter(Boolean) : [arg];
  const listed = s && s.args.length > 0 && values.every((v) => known.includes(v) || !v);
  if (listed && s.several) {
    const pick = (v: string, on: boolean) => onChange(known.filter((k) => (k === v ? on : values.includes(k))).join(","));
    return (
      <fieldset class="f-steparg" disabled={disabled}>
        <legend>{s.argLabel}</legend>
        {s.args.map((a) => (
          <Checkbox key={a.value} label={a.label} checked={values.includes(a.value)} onChange={(on) => pick(a.value, on)} />
        ))}
        <small class="f-muted">With none, whatever the change needs.</small>
      </fieldset>
    );
  }
  if (listed) return <OptionGroup legend={s.argLabel} still disabled={disabled} options={s.args.map((a) => ({ value: a.value, label: a.label, hint: a.line || undefined }))} value={arg} onChange={onChange} />;
  if (!s?.argLabel && !arg) return null;
  return <Field label={s?.argLabel || "What it is given"} hint={s?.example && `Such as ${s.example}`} value={arg} disabled={disabled} onInput={onChange} />;
}

export type FlowEditorProps = {
  /** The flow's name, for a screen reader. */
  name: string;
  steps: StepPart[];
  /** Every step a flow can have, in words. */
  known: SettingFlowStep[];
  /** What is wrong with each step, by its place from 0. */
  wrong?: ReadonlyMap<number, string[]>;
  disabled?: boolean;
  /** The step that is open at first, by its place. */
  picked?: number;
  onChange: (steps: StepPart[]) => void;
};

/**
 * FlowEditor is the steps of a flow in order. Picking one opens its options
 * and the keys that move it. It knows no step by name, because the rules are
 * the daemon's: known describes the steps, and wrong has the mistakes.
 */
export function FlowEditor({ name, steps, known, wrong, disabled, picked, onChange }: FlowEditorProps) {
  const id = useId();
  const root = useRef<HTMLDivElement>(null);
  const [open, setOpen] = useState(picked === undefined ? 0 : (steps[picked]?.k ?? 0));
  const [said, setSaid] = useState("");
  const focus = useRef("");
  const at = steps.findIndex((x) => x.k === open);
  const x = steps[at];
  const s = x && stepOf(known, x.step);
  const label = (y: StepPart) => stepLabel(known, y.step);

  useLayoutEffect(() => {
    const to = focus.current;
    if (!to) return;
    focus.current = "";
    const go = () => root.current?.querySelector<HTMLElement>(to)?.focus();
    go();
    // a menu gives the focus back to its key once it has closed
    if (to !== ADD) setTimeout(go, 50);
  });

  const place = (list: StepPart[], i: number) => `${label(list[i])}, step ${i + 1} of ${list.length}`;
  const move = (by: number) => {
    const to = at + by;
    if (disabled || to < 0 || to >= steps.length) return;
    const next = [...steps];
    next.splice(to, 0, ...next.splice(at, 1));
    setSaid(place(next, to));
    onChange(next);
  };
  const remove = () => {
    const next = steps.filter((_, i) => i !== at);
    // the one that took the place, else the one before it
    const then = next[Math.min(at, next.length - 1)];
    setOpen(then?.k ?? 0);
    focus.current = then ? `[data-step="${then.k}"]` : ADD;
    setSaid(`${label(x)} removed`);
    onChange(next);
  };
  const add = (step: string) => {
    const [fresh] = keyed([{ step }]);
    const to = placeFor(known, steps, step, at);
    const next = [...steps.slice(0, to), fresh, ...steps.slice(to)];
    setOpen(fresh.k);
    focus.current = `[data-step="${fresh.k}"]`;
    setSaid(place(next, to));
    onChange(next);
  };
  const change = (more: Partial<StepPart>) =>
    onChange(
      steps.map((y) => {
        if (y.k !== open) return y;
        const { k, step, arg, label: called } = { ...y, ...more };
        return { k, step, ...(arg && { arg }), ...(called && { label: called }) };
      }),
    );
  const bad = (i: number) => wrong?.get(i) ?? [];

  return (
    <div ref={root} class="f-flowed">
      <ol class="chain" aria-label={`Steps of ${name}, in order`}>
        {steps.map((y, i) => {
          const note = [y.label, argWords(known, y)].filter(Boolean).join(", ");
          return (
            <li key={y.k}>
              {i > 0 && <Icon name="right" size={14} class="f-muted" />}
              <button
                type="button"
                class={`step${bad(i).length ? " bad" : ""}`}
                data-step={y.k}
                aria-expanded={y.k === open}
                aria-controls={y.k === open ? `${id}-open` : undefined}
                aria-describedby={bad(i).length ? `${id}-bad-${y.k}` : undefined}
                onClick={() => setOpen(y.k === open ? 0 : y.k)}
              >
                <b>{label(y)}</b>
                {note && <small>{note}</small>}
                {bad(i).length > 0 && (
                  <span id={`${id}-bad-${y.k}`} class="why">
                    <Icon name="cross" size={14} />
                    {bad(i).join(" ")}
                  </span>
                )}
              </button>
            </li>
          );
        })}
        {!disabled && (
          <li class="add">
            <Menu label={`Add a step to ${name}`} words="Add a step" icon="plus" items={known.map((k) => ({ label: k.label, onSelect: () => add(k.name) }))} />
          </li>
        )}
      </ol>
      {x && (
        <div id={`${id}-open`} class="open" role="group" aria-label={`${label(x)}, its options`}>
          <div class="head">
            <div>
              <b>{label(x)}</b>
              <p class="f-muted">{s?.about ?? "This project's own step."}</p>
            </div>
            {!disabled && (
              <div class="keys">
                {/* off at an end and still there, so that the focus stays */}
                <Button aria-disabled={at === 0 || undefined} onClick={() => move(-1)}>
                  Earlier
                </Button>
                <Button aria-disabled={at === steps.length - 1 || undefined} onClick={() => move(1)}>
                  Later
                </Button>
                <Button kind="quiet" onClick={remove}>
                  Remove
                </Button>
              </div>
            )}
          </div>
          <Wrong texts={bad(at)} />
          <Options key={x.k} s={s} x={x} disabled={disabled} onChange={(arg) => change({ arg })} />
          {(steps.filter((y) => y.step === x.step).length > 1 || x.label) && (
            <Field key={`${x.k} label`} label="Shown as" hint="Tells it from the same step elsewhere in the flow, such as polish" value={x.label ?? ""} disabled={disabled} onInput={(called) => change({ label: called })} />
          )}
        </div>
      )}
      <p class="f-sr" role="status">
        {said}
      </p>
    </div>
  );
}

