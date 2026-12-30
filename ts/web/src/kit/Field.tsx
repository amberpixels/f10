import type { ComponentChildren, JSX, TargetedEvent } from "preact";
import { useId, useLayoutEffect, useRef, useState } from "preact/hooks";

import "./field.css";

type Box = HTMLInputElement | HTMLTextAreaElement;

interface Native {
  name?: string;
  placeholder?: string;
  disabled?: boolean;
  required?: boolean;
  autocomplete?: "current-password";
  min?: string;
  max?: string;
  inputMode?: "text" | "numeric" | "decimal";
  /** The id of a datalist. */
  list?: string;
}

export interface FieldProps extends Native {
  label: string;
  /** The label as it is drawn, where its words hold a link. */
  drawn?: ComponentChildren;
  hideLabel?: boolean;
  hint?: ComponentChildren;
  /** Takes the hint's place and says how to fix the value. */
  error?: string;
  /** For ids, commands and paths. */
  mono?: boolean;
  multiline?: boolean;
  rows?: number;
  /** The text area is as tall as its text, from rows up to a limit. */
  grow?: boolean;
  type?: "text" | "time" | "number" | "password" | "url";
  value?: string;
  defaultValue?: string;
  /** Each keystroke. */
  onInput?: (value: string) => void;
  /** The field was left, or Enter pressed, with its text changed. */
  onCommit?: (value: string) => void;
}

/** Field is a text input, or a text area with multiline. */
export function Field(props: FieldProps) {
  const { label, drawn, hideLabel, hint, error, mono, multiline, rows, grow, type, value, onInput, onCommit, ...native } = props;
  const id = useId();
  // What is typed and not yet left. A caller that hears of commits alone still
  // passes the saved value, and any re-render would put that over the typing.
  const [draft, setDraft] = useState<string>();
  const drafting = value !== undefined && !onInput;
  const note = error || hint;
  // the text as the field was entered, and whether anyone typed since
  const entered = useRef("");
  const typed = useRef(false);

  const area = useRef<HTMLTextAreaElement>(null);
  useLayoutEffect(() => {
    const el = area.current;
    // where the stylesheet can do it, it follows the width too
    if (!grow || !el || globalThis.CSS?.supports?.("field-sizing", "content")) return;
    el.style.height = "auto";
    el.style.height = `${el.scrollHeight + el.offsetHeight - el.clientHeight}px`;
  });

  // Not the change event: a time input sends one for each part typed.
  const commit = (el: Box) => {
    const from = drafting ? value : entered.current;
    // half a time is no value, and leaving brings the last one back
    if (!typed.current || el.value === from || el.validity?.badInput) return;
    typed.current = false;
    entered.current = el.value;
    onCommit?.(el.value);
  };
  const box = {
    ...native,
    id,
    // no value key without a value: beside defaultValue, preact/compat takes it for a controlled field
    ...(value !== undefined && { value: (drafting ? draft : undefined) ?? value }),
    "aria-label": hideLabel ? label : undefined,
    "aria-invalid": error ? ("true" as const) : undefined,
    "aria-describedby": note ? `${id}-note` : undefined,
    onInput: (e: TargetedEvent<Box>) => {
      typed.current = true;
      if (drafting) setDraft(e.currentTarget.value);
      onInput?.(e.currentTarget.value);
    },
    onFocus: (e: TargetedEvent<Box>) => {
      entered.current = e.currentTarget.value;
      typed.current = false;
    },
    onKeyDown: (e: TargetedEvent<Box, KeyboardEvent>) => {
      if (e.key === "Enter" && !multiline && !e.isComposing) commit(e.currentTarget);
    },
    onBlur: (e: TargetedEvent<Box>) => {
      commit(e.currentTarget);
      setDraft(undefined);
    },
  };
  return (
    <div class={`f-field${error ? " bad" : ""}${mono ? " mono" : ""}`}>
      {!hideLabel && (
        <label class="name" for={id}>
          {drawn ?? label}
        </label>
      )}
      {multiline ? (
        <textarea {...(box as JSX.IntrinsicElements["textarea"])} ref={area} class={grow ? "grow" : undefined} style={grow ? { "--rows": rows ?? 3 } : undefined} rows={rows ?? 3} />
      ) : (
        <input {...({ ...box, type: type ?? "text" } as JSX.IntrinsicElements["input"])} />
      )}
      {note && (
        <small id={`${id}-note`} class="note">
          {note}
        </small>
      )}
    </div>
  );
}
