import "./switch.css";

/**
 * Switch is one setting, on or off. It shows what its caller says and
 * nothing else: a click asks for the other state, and the switch moves once
 * the caller has it.
 */
export function Switch(props: { label: string; on: boolean; disabled?: boolean; describedBy?: string; onChange: (on: boolean) => void }) {
  return (
    <label class="f-onoff">
      <input
        type="checkbox"
        role="switch"
        checked={props.on}
        disabled={props.disabled}
        aria-label={props.label}
        aria-describedby={props.describedBy}
        onChange={(e) => {
          // the browser has moved it already
          e.currentTarget.checked = props.on;
          props.onChange(!props.on);
        }}
      />
      <span class="tr" aria-hidden="true">
        {props.on ? "On" : "Off"}
      </span>
    </label>
  );
}
