import * as menu from "@zag-js/menu";
import { normalizeProps, useMachine } from "@zag-js/preact";
import { useId } from "preact/hooks";

import { Button, IconButton } from "./Button";
import type { IconName } from "./Icon";
import { GAP } from "./gap";
import "./menu.css";
import { tabOut } from "./tabout";

export interface MenuItem {
  label: string;
  onSelect: () => void;
  /** It loses work. */
  danger?: boolean;
  disabled?: boolean;
}

/**
 * Menu holds a row's rarer actions behind one key. label names the row, such
 * as "More for ABC-12". With words the key says what is picked, such as "Add
 * a step".
 */
export function Menu({ label, items, words, icon }: { label: string; items: MenuItem[]; words?: string; icon?: IconName }) {
  const service = useMachine(menu.machine, {
    id: useId(),
    positioning: { strategy: "fixed", placement: words ? "bottom-start" : "bottom-end", gutter: GAP },
    // two actions may share a label, never a place
    onSelect: ({ value }) => items[Number(value)]?.onSelect(),
  });
  const api = menu.connect(service, normalizeProps);
  const content = api.getContentProps();
  const trigger = api.getTriggerProps();
  return (
    <>
      {words ? (
        <Button kind="quiet" icon={icon} aria-label={label} {...trigger}>
          {words}
        </Button>
      ) : (
        <IconButton icon="more" label={label} {...trigger} />
      )}
      <div {...api.getPositionerProps()} class="f-menu-at">
        <div {...content} onKeyDown={tabOut(content, trigger, api.setOpen)} class="f-menu" aria-label={label}>
          {items.map((it, i) => (
            <div
              key={i}
              {...api.getItemProps({ value: String(i), disabled: it.disabled, valueText: it.label })}
              class={it.danger ? "item danger" : "item"}
            >
              {it.label}
            </div>
          ))}
        </div>
      </div>
    </>
  );
}
