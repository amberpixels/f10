import * as popover from "@zag-js/popover";
import { normalizeProps, useMachine } from "@zag-js/preact";
import type { ComponentChildren } from "preact";
import { useId } from "preact/hooks";

import { Button } from "./Button";
import { Icon } from "./Icon";
import "./popover.css";

/** Popover is a key and a panel under it, which stays open while you choose in it. */
export function Popover(props: { label: string; children: ComponentChildren }) {
  const service = useMachine(popover.machine, {
    id: useId(),
    // the panel stands beside its key in the page, so Tab needs no help to reach it
    portalled: false,
    positioning: { strategy: "fixed", placement: "bottom-end", gutter: 4 },
  });
  const api = popover.connect(service, normalizeProps);
  return (
    <>
      <Button {...api.getTriggerProps()}>
        {props.label}
        <Icon name="down" size={14} />
      </Button>
      <div {...api.getPositionerProps()} class="f-popover-at">
        <div {...api.getContentProps()} class="f-popover" aria-label={props.label}>
          {props.children}
        </div>
      </div>
    </>
  );
}
