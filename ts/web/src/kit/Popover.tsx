import * as popover from "@zag-js/popover";
import { normalizeProps, useMachine } from "@zag-js/preact";
import type { ButtonHTMLAttributes, ComponentChildren } from "preact";
import { useId } from "preact/hooks";

import { Button } from "./Button";
import { GAP } from "./gap";
import { Icon } from "./Icon";
import "./popover.css";

type Trigger = Omit<ButtonHTMLAttributes<HTMLButtonElement>, "size" | "icon" | "label" | "class" | "className">;

export interface PopoverProps {
  label: string;
  /** Draws the key itself, with the props it takes, where the kit's button does not fit. */
  trigger?: (props: Trigger) => ComponentChildren;
  /** The panel's own class beside the kit's. */
  class?: string;
  placement?: "bottom-start" | "bottom-end" | "top-end";
  /** Set to hold the panel's state outside, for a panel that a shortcut opens too. */
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  children: ComponentChildren;
}

/** Popover is a key and a panel under it, which stays open while you choose in it. */
export function Popover(props: PopoverProps) {
  const service = useMachine(popover.machine, {
    id: useId(),
    // the panel stands beside its key in the page, so Tab needs no help to reach it
    portalled: false,
    positioning: { strategy: "fixed", placement: props.placement ?? "bottom-end", gutter: GAP },
    open: props.open,
    onOpenChange: ({ open }) => props.onOpenChange?.(open),
  });
  const api = popover.connect(service, normalizeProps);
  const key = api.getTriggerProps() as Trigger;
  return (
    <>
      {props.trigger ? (
        props.trigger(key)
      ) : (
        <Button {...key}>
          {props.label}
          <Icon name="down" size={14} />
        </Button>
      )}
      <div {...api.getPositionerProps()} class="f-popover-at">
        <div {...api.getContentProps()} class={props.class ? `f-popover ${props.class}` : "f-popover"} aria-label={props.label}>
          {props.children}
        </div>
      </div>
    </>
  );
}
