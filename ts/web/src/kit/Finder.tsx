import * as dialog from "@zag-js/dialog";
import { normalizeProps, Portal, useMachine } from "@zag-js/preact";
import type { ComponentChildren, Ref } from "preact";
import { useId, useRef } from "preact/hooks";

import { IconButton } from "./Button";
import "./field.css";
import { Icon } from "./Icon";
import { PickList, type PickRow, usePick } from "./PickList";
import "./sidepanel.css";
import "./finder.css";

export interface FinderProps {
  label: string;
  placeholder?: string;
  open: boolean;
  onClose: () => void;
  text: string;
  onInput: (text: string) => void;
  rows: PickRow[];
  /** What the rows are when it is not plain from the text, such as "Opened last". */
  head?: string;
  note?: ComponentChildren;
  onPick: (row: PickRow) => void;
  /** Enter with the marked row, for a caller whose rows may not be the text's yet. onPick without it. */
  onEnter?: (row?: PickRow) => void;
}

/** Finder is one field over any page and the rows it finds. The caller searches. Escape closes it and gives the focus back. */
export function Finder(props: FinderProps) {
  const field = useRef<HTMLInputElement>(null);
  const service = useMachine(dialog.machine, {
    id: useId(),
    open: props.open,
    onOpenChange: ({ open }) => !open && props.onClose(),
    initialFocusEl: () => field.current,
  });
  const api = dialog.connect(service, normalizeProps);
  if (!api.open) return null;
  return (
    <Portal>
      <div {...api.getBackdropProps()} class="f-veil f-finder-veil" />
      <div {...api.getPositionerProps()} class="f-finder-at">
        <div {...api.getContentProps()} class="f-finder" aria-label={props.label}>
          <Body {...props} field={field} />
        </div>
      </div>
    </Portal>
  );
}

/** Body is there only while the finder is open, so that each opening starts with the mark on the first row. */
function Body(props: FinderProps & { field: Ref<HTMLInputElement> }) {
  const pick = usePick({
    rows: props.rows,
    text: props.text,
    onPick: props.onPick,
    onEnter: props.onEnter ?? ((row) => row && !row.off && props.onPick(row)),
  });
  return (
    <>
      <div class="top">
        <div class="f-search">
          <Icon name="search" size={16} />
          <input
            ref={props.field}
            type="text"
            role="combobox"
            aria-expanded="true"
            autocomplete="off"
            spellcheck={false}
            enterkeyhint="go"
            aria-label={props.label}
            placeholder={props.placeholder ?? props.label}
            value={props.text}
            onInput={(e) => props.onInput(e.currentTarget.value)}
            {...pick.field}
          />
        </div>
        <IconButton icon="cross" label="Close" onClick={props.onClose} />
      </div>
      {props.head && <p class="head">{props.head}</p>}
      <PickList label={props.label} note={props.note} {...pick.list} />
    </>
  );
}
