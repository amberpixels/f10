import { type Choice, option } from "./options";
import "./segmented.css";

/** Segmented switches between two to four filters of one list. */
export function Segmented(props: { label: string; options: Choice[]; value: string; disabled?: boolean; describedBy?: string; onChange: (value: string) => void }) {
  return (
    <div class="f-seg" role="group" aria-label={props.label} aria-describedby={props.describedBy}>
      {props.options.map(option).map((o) => (
        <button key={o.value} type="button" disabled={props.disabled || o.disabled} aria-pressed={o.value === props.value} onClick={() => props.onChange(o.value)}>
          {o.label}
        </button>
      ))}
    </div>
  );
}
