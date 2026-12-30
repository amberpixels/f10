import * as dialog from "@zag-js/dialog";
import { normalizeProps, Portal, useMachine } from "@zag-js/preact";
import type { ComponentChildren } from "preact";
import { useId, useRef } from "preact/hooks";

import { IconButton } from "./Button";
import "./sidepanel.css";

/**
 * SidePanel opens over the page, from the right, and takes the whole screen on
 * a phone. Escape, the cross and a press outside call onClose, which may
 * leave it open to ask about unsent text first. lead is one line under the
 * title. wide is the form for reading: it starts on its title, because a
 * document may end in a field. links stand over the title, and backTo is what
 * gets the focus on close, where that is not what had it before.
 */
export function SidePanel(props: {
  title: string;
  lead?: ComponentChildren;
  open: boolean;
  wide?: boolean;
  links?: ComponentChildren;
  backTo?: () => HTMLElement | null;
  onClose: () => void;
  children: ComponentChildren;
}) {
  const body = useRef<HTMLDivElement>(null);
  const title = useRef<HTMLHeadingElement>(null);
  const service = useMachine(dialog.machine, {
    id: useId(),
    open: props.open,
    onOpenChange: ({ open }) => !open && props.onClose(),
    // never the cross: its tooltip would open with it and take the first Escape
    finalFocusEl: props.backTo,
    initialFocusEl: () =>
      (props.wide ? null : body.current)?.querySelector<HTMLElement>(
        "input:not(:disabled, [type=hidden]), textarea:not(:disabled), select:not(:disabled), [role=combobox]:not(:disabled)",
      ) ?? title.current,
  });
  const api = dialog.connect(service, normalizeProps);
  if (!api.open) return null;
  return (
    <Portal>
      <div {...api.getBackdropProps()} class="f-veil" />
      <div {...api.getPositionerProps()} class={props.wide ? "f-drawer-at wide" : "f-drawer-at"}>
        <div {...api.getContentProps()} class="f-drawer">
          <header>
            <div>
              {props.links && <p class="links">{props.links}</p>}
              <h2 {...api.getTitleProps()} ref={title} tabIndex={-1}>
                {props.title}
              </h2>
              {props.lead && <p class="f-muted">{props.lead}</p>}
            </div>
            <IconButton icon="cross" label="Close" onClick={props.onClose} />
          </header>
          <div ref={body} class="body">
            {props.children}
          </div>
        </div>
      </div>
    </Portal>
  );
}
