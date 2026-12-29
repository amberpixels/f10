import * as picker from "@zag-js/date-picker";
import { normalizeProps, useMachine } from "@zag-js/preact";
import type { ComponentChildren, JSX } from "preact";
import { useId, useRef, useState } from "preact/hooks";

import { IconButton } from "./Button";
import "./datefield.css";
import "./field.css";

/** parse reads YYYY-MM-DD, undefined for any other text and for a day no month has. */
function parse(text: string) {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(text)) return undefined;
  try {
    return picker.parse(text);
  } catch {
    return undefined;
  }
}

/**
 * DateField is a day as YYYY-MM-DD, typed or picked from a calendar, or empty.
 * onCommit hears of it on leaving, on Enter and on a pick. A day before min
 * becomes min, and text that is no day brings back the last one.
 */
export function DateField(props: {
  label: string;
  value: string;
  min?: string;
  /** The zone whose today is marked, the browser's when left out. */
  zone?: string;
  name?: string;
  hint?: ComponentChildren;
  disabled?: boolean;
  onCommit: (value: string) => void;
}) {
  const id = useId();
  const box = useRef<HTMLInputElement>(null);
  const [draft, setDraft] = useState<string>();
  const { value } = props;
  const day = parse(value);
  const min = parse(props.min ?? "");

  const service = useMachine(picker.machine, {
    id,
    // English words, with weeks from Monday
    locale: "en-GB",
    startOfWeek: 1,
    outsideDaySelectable: true,
    timeZone: props.zone || Intl.DateTimeFormat().resolvedOptions().timeZone,
    disabled: props.disabled,
    min,
    // Zag would raise a saved day before min, show min as chosen, and then hear no change when it is picked
    value: day && !(min && day.compare(min) < 0) ? [day] : [],
    format: (d) => d.toString(),
    positioning: { strategy: "fixed", placement: "bottom-start", gutter: 4 },
    onValueChange: ({ valueAsString }) => {
      setDraft(undefined);
      box.current?.focus();
      if (valueAsString[0] && valueAsString[0] !== value) props.onCommit(valueAsString[0]);
    },
  });
  const api = picker.connect(service, normalizeProps);

  const settle = (el: HTMLInputElement) => {
    const text = el.value.trim();
    // left as it was: a saved day that has fallen behind min stays
    if (text === value) return setDraft(undefined);
    const typed = parse(text);
    const next = !text ? "" : !typed ? value : min && typed.compare(min) < 0 ? min.toString() : typed.toString();
    // at once, for a form that reads the input as it is sent
    el.value = next;
    setDraft(undefined);
    if (next !== value) props.onCommit(next);
  };

  // The input is ours, not getInputProps: Zag takes the characters allowed from
  // the locale, which drops the hyphens here, and reports an emptied field at once.
  // Zag must not find it either: it would write a day of its own over the value and the typing.
  const input: JSX.IntrinsicElements["input"] = {
    id: `${id}-in`,
    name: props.name,
    disabled: props.disabled,
    value: draft ?? value,
    onInput: (e) => setDraft(e.currentTarget.value),
    onKeyDown: (e) => e.key === "Enter" && settle(e.currentTarget),
    onBlur: (e) => settle(e.currentTarget),
  };
  return (
    <div {...api.getRootProps()} class="f-field f-date">
      <label class="name" for={`${id}-in`}>
        {props.label}
      </label>
      <div {...api.getControlProps()} class="in">
        <input
          {...input}
          type="text"
          ref={box}
          inputmode="numeric"
          autocomplete="off"
          placeholder="YYYY-MM-DD"
          aria-describedby={props.hint ? `${id}-note` : undefined}
        />
        <IconButton icon="calendar" {...api.getTriggerProps()} label={`Pick a day for ${props.label}`} />
      </div>
      <div {...api.getPositionerProps()} class="f-cal-at">
        <div {...api.getContentProps()} class="f-cal">
          <div class="month">
            <IconButton icon="left" {...api.getPrevTriggerProps({ view: "day" })} label="Earlier month" />
            <span aria-live="polite">{api.visibleRangeText.start}</span>
            <IconButton icon="right" {...api.getNextTriggerProps({ view: "day" })} label="Later month" />
          </div>
          <table {...api.getTableProps({ view: "day" })}>
            <thead {...api.getTableHeadProps({ view: "day" })}>
              <tr {...api.getTableRowProps({ view: "day" })}>
                {api.weekDays.map((d) => (
                  <th key={d.long} scope="col" aria-label={d.long}>
                    {d.short}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody {...api.getTableBodyProps({ view: "day" })}>
              {api.weeks.map((week) => (
                <tr key={week[0].toString()} {...api.getTableRowProps({ view: "day" })}>
                  {week.map((d) => (
                    <td key={d.toString()} {...api.getDayTableCellProps({ value: d })}>
                      <div {...api.getDayTableCellTriggerProps({ value: d })} class="day">
                        {d.day}
                      </div>
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>
      {props.hint && (
        <small id={`${id}-note`} class="note">
          {props.hint}
        </small>
      )}
    </div>
  );
}
