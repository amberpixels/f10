import * as combobox from "@zag-js/combobox";
import { normalizeProps, useMachine } from "@zag-js/preact";
import type { Ref } from "preact";
import { useId, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";

import "./field.css";
import { GAP } from "./gap";
import { Icon } from "./Icon";
import "./list.css";
import { matches } from "./options";

export interface Suggestion {
  id: string;
  title: string;
  /** Why it is offered. */
  why?: string;
}

interface Common {
  label: string;
  placeholder?: string;
  name?: string;
  disabled?: boolean;
}

interface FilterProps extends Common {
  value: string;
  onInput: (value: string) => void;
  /** The field itself, for a shortcut that puts the focus in it. */
  inputRef?: Ref<HTMLInputElement>;
}

interface FindProps extends Common {
  suggestions: Suggestion[];
  /** Each keystroke, for a caller that looks further suggestions up. */
  onInput?: (value: string) => void;
  onPick: (picked: Suggestion) => void;
}

/**
 * SearchField filters a list the caller draws, or, with suggestions, finds one
 * of them by id or by words of its title. There Enter picks the marked one and
 * Escape closes the list and keeps the text.
 */
export function SearchField(props: FilterProps | FindProps) {
  return "suggestions" in props ? <Find {...props} /> : <Filter {...props} />;
}

function Filter({ label, placeholder, onInput, inputRef, ...native }: FilterProps) {
  return (
    <div class="f-search">
      <Icon name="search" size={16} />
      <input
        {...native}
        ref={inputRef}
        type="text"
        role="searchbox"
        autocomplete="off"
        aria-label={label}
        placeholder={placeholder ?? label}
        onInput={(e) => onInput(e.currentTarget.value)}
      />
    </div>
  );
}

function Find(props: FindProps) {
  const [text, setText] = useState("");
  const shown = text.trim() ? props.suggestions.filter((s) => matches(`${s.id} ${s.title}`, text.trim())) : props.suggestions;
  const key = JSON.stringify(shown);
  const collection = useMemo(
    () => combobox.collection<Suggestion>({ items: shown, itemToValue: (s) => s.id, itemToString: (s) => s.title }),
    [key],
  );
  const service = useMachine(combobox.machine, {
    id: useId(),
    collection,
    name: props.name,
    disabled: props.disabled,
    placeholder: props.placeholder ?? props.label,
    openOnClick: true,
    // a pick empties the field, and other text may stay in it
    selectionBehavior: "clear",
    allowCustomValue: true,
    value: [],
    positioning: { strategy: "fixed", placement: "bottom-start", gutter: GAP },
    onInputValueChange: ({ inputValue }) => {
      setText(inputValue);
      props.onInput?.(inputValue);
    },
    onValueChange: ({ value }) => {
      const picked = props.suggestions.find((s) => s.id === value[0]);
      if (picked) props.onPick(picked);
    },
  });
  const api = combobox.connect(service, normalizeProps);

  // Zag's own autohighlight marks nothing when the text leaves the matches as they were, or after a click
  const typed = useRef("");
  useLayoutEffect(() => {
    const kept = typed.current === text && shown.some((s) => s.id === api.highlightedValue);
    if (!api.open || !text.trim() || kept) return;
    typed.current = text;
    if (shown[0]) api.setHighlightValue(shown[0].id);
  }, [text, key, api.open]);

  return (
    <div {...api.getRootProps()} class="f-search">
      <div {...api.getControlProps()} class="in">
        <Icon name="search" size={16} />
        <input {...(api.getInputProps() as object)} aria-label={props.label} />
      </div>
      <div {...api.getPositionerProps()} class="f-list-at">
        <div {...api.getContentProps()} class="f-list opts" aria-label={props.label}>
          {shown.map((s) => (
            <div key={s.id} {...api.getItemProps({ item: s })} class="opt">
              <span class="id">{s.id}</span>
              <span class="what">
                {s.title}
                {s.why && <small>{s.why}</small>}
              </span>
            </div>
          ))}
          {!shown.length && <div class="none">No task matches</div>}
        </div>
      </div>
    </div>
  );
}
