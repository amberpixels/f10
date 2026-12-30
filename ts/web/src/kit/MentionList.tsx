import { trackDismissableElement } from "@zag-js/dismissable";
import { getPlacement } from "@zag-js/popper";
import type { ComponentProps } from "preact";
import { useLayoutEffect, useRef } from "preact/hooks";

import { caretRect } from "./caret";
import { GAP } from "./gap";
import "./mentionlist.css";
import { PickList } from "./PickList";

/**
 * MentionList is a PickList at a place in a field's text, under its line or
 * over it where there is no room. It is drawn beside the field, never at the
 * end of the page: a panel would take a press there as one outside of it.
 */
export function MentionList(
  props: ComponentProps<typeof PickList> & {
    field: () => HTMLInputElement | HTMLTextAreaElement | null;
    /** The place in the text it stands at. */
    at: number;
    /** Nothing to draw yet. Escape already closes it. */
    hidden?: boolean;
    /** Escape, or a press outside. */
    onClose: (escape: boolean) => void;
  },
) {
  const { field, at, hidden, onClose, ...list } = props;
  const box = useRef<HTMLDivElement>(null);
  const close = useRef(onClose);
  close.current = onClose;

  // one of Zag's layers, so that Escape closes this and not the panel under it
  useLayoutEffect(
    () => trackDismissableElement(box.current, { type: "listbox", exclude: () => [field()], onDismiss: (e) => close.current(e?.type === "keydown") }),
    [],
  );
  // placed anew when its rows change: the height a short list was given would keep a longer one from going over the line
  useLayoutEffect(() => {
    const el = field();
    if (!el || hidden) return;
    box.current?.style.removeProperty("--available-height");
    const rect = () => {
      const caret = caretRect(el, at);
      if (!(typeof matchMedia === "function" && matchMedia("(max-width: 600px)").matches)) return caret;
      const { left, width } = el.getBoundingClientRect();
      return new DOMRect(left, caret.y, width, caret.height);
    };
    return getPlacement(
      { contextElement: el, getBoundingClientRect: rect },
      () => box.current,
      { strategy: "fixed", placement: "bottom-start", gutter: GAP },
    );
  }, [at, hidden, list.rows.length, list.note]);

  return (
    <div ref={box} class="f-mention" hidden={hidden}>
      <PickList {...list} />
    </div>
  );
}
