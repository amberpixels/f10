import { normalizeProps, useMachine } from "@zag-js/preact";
import * as tooltip from "@zag-js/tooltip";
import type { ComponentChildren } from "preact";
import { useId } from "preact/hooks";

import "./tooltip.css";

/**
 * Tooltip shows a few words on hover and on keyboard focus. Touch never sees
 * it, so it holds nothing that is said nowhere else, and no link. children puts the props on the control.
 */
export function Tooltip(props: {
  text: ComponentChildren;
  /** The control's own id, when another machine set one: both look the control up by it. */
  triggerId?: string;
  off?: boolean;
  /** The control's name already says the text, so a screen reader is not told twice. */
  repeatsLabel?: boolean;
  /** Where it stands, under the control where nothing is said. */
  placement?: "bottom" | "right";
  children: (trigger: Record<string, unknown>) => ComponentChildren;
}) {
  const id = useId();
  const service = useMachine(tooltip.machine, {
    id,
    ids: props.triggerId ? { trigger: props.triggerId } : undefined,
    disabled: props.off,
    positioning: { strategy: "fixed", placement: props.placement ?? "bottom", gutter: 6 },
  });
  const api = tooltip.connect(service, normalizeProps);
  const trigger = api.getTriggerProps() as Record<string, unknown>;
  if (props.repeatsLabel) delete trigger["aria-describedby"];
  return (
    <>
      {props.children(trigger)}
      {api.open && !props.off && (
        <div {...api.getPositionerProps()} class="f-tip-at">
          <div {...api.getContentProps()} class="f-tip">
            {props.text}
          </div>
        </div>
      )}
    </>
  );
}
