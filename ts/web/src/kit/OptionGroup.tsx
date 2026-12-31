import type { ComponentChildren, TargetedEvent } from "preact";
import { useId } from "preact/hooks";

import "./checkbox.css";
import { type Choice, option } from "./options";
import "./optiongroup.css";

const ARROWS: Record<string, number> = { ArrowDown: 1, ArrowRight: 1, ArrowUp: -1, ArrowLeft: -1 };

/**
 * OptionGroup is one choice out of a few that need a line each. With still
 * set it shows what its caller says and nothing else, for a choice that may
 * be refused: an arrow then only moves the focus, and Space, Enter or a click
 * asks for the option.
 */
export function OptionGroup(props: {
  legend: ComponentChildren;
  options: Choice[];
  value: string;
  disabled?: boolean;
  still?: boolean;
  describedBy?: string;
  onChange: (value: string) => void;
}) {
  const id = useId();
  const boxes = (of: Element) => [...of.closest("fieldset")!.querySelectorAll<HTMLInputElement>("input:not(:disabled)")];
  const onKey = (e: TargetedEvent<HTMLInputElement, KeyboardEvent>) => {
    const el = e.currentTarget;
    if (e.key === "Enter") {
      e.preventDefault();
      if (el.value !== props.value) props.onChange(el.value);
    } else if (ARROWS[e.key]) {
      e.preventDefault();
      const all = boxes(el);
      all[(all.indexOf(el) + ARROWS[e.key] + all.length) % all.length].focus();
    }
  };
  return (
    <fieldset class="f-opts" disabled={props.disabled} aria-describedby={props.describedBy}>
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
            onKeyDown={props.still ? onKey : undefined}
            onChange={(e) => {
              // the browser has moved the mark already
              if (props.still) for (const box of boxes(e.currentTarget)) box.checked = box.value === props.value;
              props.onChange(o.value);
            }}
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
