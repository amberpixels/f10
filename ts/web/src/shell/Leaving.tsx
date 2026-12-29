import { useEffect, useRef } from "preact/hooks";

import { Button } from "../kit/Button";
import { Icon } from "../kit/Icon";
import { leaveAnyway, leaving } from "../unsent";
import "./leaving.css";

/** Leaving asks before a switch, a key or a notification loses what was typed and not sent. */
export function Leaving() {
  const box = useRef<HTMLDivElement>(null);
  const from = useRef<Element | null>(null);
  const to = leaving.value;
  useEffect(() => {
    if (!to) return;
    from.current = document.activeElement;
    box.current?.querySelector<HTMLElement>("[data-stay]")?.focus();
  }, [to]);
  if (!to) return null;
  const stay = () => {
    leaving.value = "";
    (from.current as HTMLElement | null)?.focus?.();
  };
  return (
    <div
      ref={box}
      class="f-leaving"
      role="alertdialog"
      aria-labelledby="f-leaving-text"
      onKeyDown={(e) => {
        if (e.key === "Escape") stay();
      }}
    >
      <Icon name="warn" class="f-warn" />
      <p id="f-leaving-text">Your text is not sent. Leaving this page loses it.</p>
      <Button data-stay onClick={stay}>
        Stay
      </Button>
      <Button kind="danger" onClick={leaveAnyway}>
        Leave anyway
      </Button>
    </div>
  );
}
