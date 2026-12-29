import type { ComponentChildren } from "preact";
import { useId } from "preact/hooks";

import "./checkbox.css";

/** Checkbox turns one fact on, or selects a row. In a row, hide the label and name the task in it. */
export function Checkbox(props: {
  label: string;
  hideLabel?: boolean;
  hint?: ComponentChildren;
  checked: boolean;
  disabled?: boolean;
  name?: string;
  onChange: (checked: boolean) => void;
}) {
  const id = useId();
  return (
    <label class="f-check">
      <input
        type="checkbox"
        name={props.name}
        checked={props.checked}
        disabled={props.disabled}
        aria-label={props.label}
        aria-describedby={props.hint && !props.hideLabel ? id : undefined}
        onChange={(e) => props.onChange(e.currentTarget.checked)}
      />
      {!props.hideLabel && (
        <span>
          {props.label}
          {props.hint && <small id={id}>{props.hint}</small>}
        </span>
      )}
    </label>
  );
}
