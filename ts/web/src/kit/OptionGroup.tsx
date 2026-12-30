import type { ComponentChildren } from "preact";
import { useId } from "preact/hooks";

import "./checkbox.css";
import { type Choice, option } from "./options";
import "./optiongroup.css";

/** OptionGroup is one choice out of a few that need a line each. */
export function OptionGroup(props: {
  legend: ComponentChildren;
  options: Choice[];
  value: string;
  disabled?: boolean;
  onChange: (value: string) => void;
}) {
  const id = useId();
  return (
    <fieldset class="f-opts" disabled={props.disabled}>
      <legend>{props.legend}</legend>
      {props.options.map(option).map((o, i) => (
        <label key={o.value} class={o.value === props.value ? "f-opt on" : "f-opt"}>
          <input
            type="radio"
            name={id}
            value={o.value}
            checked={o.value === props.value}
            disabled={o.disabled}
            aria-label={o.label}
            aria-describedby={o.hint ? `${id}-${i}` : undefined}
            onChange={() => props.onChange(o.value)}
          />
          <span>
            <b>{o.label}</b>
            {o.hint && <small id={`${id}-${i}`}>{o.hint}</small>}
          </span>
        </label>
      ))}
    </fieldset>
  );
}
