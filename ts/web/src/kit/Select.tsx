import { normalizeProps, useMachine } from "@zag-js/preact";
import * as select from "@zag-js/select";
import type { ComponentChildren } from "preact";
import { useId, useLayoutEffect, useMemo, useState } from "preact/hooks";

import "./field.css";
import { GAP } from "./gap";
import { Icon } from "./Icon";
import "./list.css";
import { type Choice, matches, type Option, option } from "./options";
import { tabOut } from "./tabout";

type Filled = Option & { label: string };

/** Past this many options the list gets a Find field. */
const SHORT = 8;

/** runs splits options where the group changes. */
function runs(options: Filled[]): Filled[][] {
  const out: Filled[][] = [];
  for (const o of options) {
    const last = out.at(-1);
    if (last && last[0].group === o.group) last.push(o);
    else out.push([o]);
  }
  return out;
}

/** Select is one value out of a known set, in a list of our own. It is as wide as its longest value, up to a limit. */
export function Select(props: {
  label: string;
  options: Choice[];
  value: string;
  /** The label is for a screen reader alone, where the name stands beside the box already. */
  hideLabel?: boolean;
  hint?: ComponentChildren;
  /** What else describes it, by id. */
  describedBy?: string;
  disabled?: boolean;
  onChange: (value: string) => void;
}) {
  const id = useId();
  const [find, setFind] = useState("");
  const all = props.options.map(option);
  const long = all.length > SHORT;
  const shown = long && find.trim() ? all.filter((o) => matches(`${o.label} ${o.hint ?? ""}`, find.trim())) : all;
  // the machine compares collections by identity, and callers write their options inline
  const key = JSON.stringify(shown);
  const collection = useMemo(
    () =>
      select.collection<Filled>({
        items: shown,
        itemToValue: (o) => o.value,
        itemToString: (o) => o.label,
        isItemDisabled: (o) => !!o.disabled,
      }),
    [key],
  );
  const service = useMachine(select.machine, {
    id,
    collection,
    // with Find, the open list is a dialog that holds an input and the listbox
    composite: !long,
    disabled: props.disabled,
    value: [props.value],
    positioning: { strategy: "fixed", placement: "bottom-start", gutter: GAP },
    onValueChange: ({ value }) => value[0] !== undefined && props.onChange(value[0]),
    onOpenChange: ({ open }) => !open && setFind(""),
  });
  const api = select.connect(service, normalizeProps);

  // the marked option may have just been filtered away, which leaves Enter nothing to pick
  useLayoutEffect(() => {
    if (!long || !api.open) return;
    const first = shown.find((o) => !o.disabled);
    if (first) api.setHighlightValue(first.value);
    else api.clearHighlightValue();
  }, [find]);

  const content = api.getContentProps();
  const trigger = api.getTriggerProps();
  // Zag gives the inner listbox no id, and Find has to name it
  const list = long ? { ...api.getListProps(), id: `${id}-list` } : {};
  const active = (list as Record<string, string | undefined>)["aria-activedescendant"];
  const widest = all.reduce((longest, o) => (o.label.length > longest.length ? o.label : longest), "");
  const current = all.find((o) => o.value === props.value);
  const row = (o: Filled) => (
    <div key={o.value} {...api.getItemProps({ item: o })} class="opt">
      <span class="tick">{o.value === props.value && <Icon name="check" />}</span>
      <span class="what">
        {o.label}
        {o.hint && <small>{o.hint}</small>}
      </span>
    </div>
  );
  return (
    <div {...api.getRootProps()} class="f-field">
      <label {...api.getLabelProps()} class={props.hideLabel ? "f-sr" : "name"}>
        {props.label}
      </label>
      <div {...api.getControlProps()} class="f-select">
        <button {...trigger} class="box" aria-describedby={[props.hint && `${id}-note`, props.describedBy].filter(Boolean).join(" ") || undefined}>
          <span class="v" data-widest={widest}>
            {current?.label ?? props.value}
          </span>
          <Icon name="down" size={16} />
        </button>
        <div {...api.getPositionerProps()} class="f-list-at">
          <div {...content} onKeyDown={tabOut(content, trigger, api.setOpen)} class="f-list">
            {long && (
              <div class="f-search">
                <Icon name="search" size={16} />
                <input
                  type="text"
                  role="combobox"
                  autocomplete="off"
                  aria-label={`Find in ${props.label}`}
                  aria-expanded="true"
                  aria-autocomplete="list"
                  aria-controls={`${id}-list`}
                  aria-activedescendant={active}
                  placeholder="Find"
                  value={find}
                  onInput={(e) => setFind(e.currentTarget.value)}
                  // the list above would take these from the text: a space there picks the marked option
                  onKeyDown={(e) => [" ", "Home", "End"].includes(e.key) && e.stopPropagation()}
                />
              </div>
            )}
            <div {...list} class="opts">
              {runs(shown).map((run, i) =>
                run[0].group ? (
                  <div key={run[0].value} {...api.getItemGroupProps({ id: String(i) })}>
                    <div {...api.getItemGroupLabelProps({ htmlFor: String(i) })} class="head">
                      {run[0].group}
                    </div>
                    {run.map(row)}
                  </div>
                ) : (
                  run.map(row)
                ),
              )}
            </div>
            {!shown.length && (
              <div class="none" role="status">
                Nothing matches
              </div>
            )}
          </div>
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
