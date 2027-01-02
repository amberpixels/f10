import { useLayoutEffect, useRef } from "preact/hooks";

import { type Choice, option } from "./options";
import "./segmented.css";

/** Segmented switches between the filters of one list, a few words each. More than fit scroll sideways in it. */
export function Segmented(props: { label: string; options: Choice[]; value: string; disabled?: boolean; describedBy?: string; onChange: (value: string) => void }) {
  const box = useRef<HTMLDivElement>(null);
  // the box alone moves: scrollIntoView would move the page too
  useLayoutEffect(() => {
    const el = box.current!;
    const on = el.querySelector<HTMLElement>("[aria-pressed=true]");
    if (!on || el.scrollWidth <= el.clientWidth) return;
    const by = on.getBoundingClientRect().left - el.getBoundingClientRect().left;
    el.scrollLeft += by - (el.clientWidth - on.offsetWidth) / 2;
  }, [props.value]);
  return (
    <div ref={box} class="f-seg" role="group" aria-label={props.label} aria-describedby={props.describedBy}>
      {props.options.map(option).map((o) => (
        <button key={o.value} type="button" disabled={props.disabled || o.disabled} aria-pressed={o.value === props.value} onClick={() => props.onChange(o.value)}>
          {o.label}
        </button>
      ))}
    </div>
  );
}
