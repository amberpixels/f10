import { mergeProps } from "@zag-js/preact";
import type { ButtonHTMLAttributes, ComponentChildren } from "preact";

import "./button.css";
import { Icon, type IconName } from "./Icon";
import { Tooltip } from "./Tooltip";

const cx = (...names: (string | false | undefined)[]) => names.filter(Boolean).join(" ");

type Rest = Omit<ButtonHTMLAttributes<HTMLButtonElement>, "size" | "icon" | "label" | "class" | "className">;

export interface ButtonProps extends Rest {
  /** primary is the one key of a view for your move, quiet a minor action, danger one that loses work. */
  kind?: "primary" | "quiet" | "danger";
  size?: "large";
  icon?: IconName;
  /** From the click until the answer. The button takes no second click meanwhile. */
  busy?: boolean;
  busyLabel?: string;
  children?: ComponentChildren;
}

/** hold stops a busy button's click, and the submit it would send. */
const hold = (e: MouseEvent) => {
  e.preventDefault();
  e.stopPropagation();
};

export function Button({ kind, size, icon, busy, busyLabel, children, ...rest }: ButtonProps) {
  return (
    <button
      type="button"
      {...rest}
      class={cx("f-btn", kind, size)}
      // not disabled, which would drop the keyboard's focus to the page
      {...(busy && { "aria-disabled": "true" as const, "aria-busy": "true" as const, onClick: hold })}
    >
      {busy ? <Icon name="run" class="f-spin" /> : icon && <Icon name={icon} />}
      {(busy && busyLabel) || children}
    </button>
  );
}

export interface IconButtonProps extends Rest {
  icon: IconName;
  /** What it does, for a screen reader and the tooltip. */
  label: string;
  kind?: "quiet" | "raised";
}

/** IconButton also takes a menu's or a dialog's trigger props, its id included. */
export function IconButton({ icon, label, kind = "quiet", ...rest }: IconButtonProps) {
  const open = String(rest["aria-expanded"]) === "true";
  return (
    <Tooltip text={label} triggerId={rest.id as string | undefined} off={open} repeatsLabel>
      {(tip) => (
        <button
          type="button"
          {...mergeProps(tip, rest as Record<string, unknown>)}
          class={cx("f-btn icon", kind === "quiet" && "quiet")}
          aria-label={label}
        >
          <Icon name={icon} size={16} />
        </button>
      )}
    </Tooltip>
  );
}
