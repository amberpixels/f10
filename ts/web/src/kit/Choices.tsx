import "./choices.css";
import { type Choice, option } from "./options";

/**
 * Choices is several out of a few short ones, such as days. Like Switch, it
 * shows what its caller says, and a click asks for that choice to be in or out.
 */
export function Choices(props: {
  label: string;
  options: Choice[];
  value: string[];
  disabled?: boolean;
  describedBy?: string;
  onChange: (value: string, on: boolean) => void;
}) {
  return (
    <div class="f-choices" role="group" aria-label={props.label} aria-describedby={props.describedBy}>
      {props.options.map(option).map((o) => {
        const on = props.value.includes(o.value);
        return (
          <label key={o.value}>
            <input
              type="checkbox"
              checked={on}
              disabled={props.disabled || o.disabled}
              aria-label={o.label}
              onChange={(e) => {
                const wants = e.currentTarget.checked;
                e.currentTarget.checked = on;
                props.onChange(o.value, wants);
              }}
            />
            <span aria-hidden="true">{o.label}</span>
          </label>
        );
      })}
    </div>
  );
}
