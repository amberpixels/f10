import { useId, useLayoutEffect, useRef } from "preact/hooks";

import { Button } from "../kit/Button";
import "./settings.css";

/** Sure asks before something is saved that acts by itself or cannot be taken back. The focus goes to the safe answer, and Escape is a no. */
export function Sure(props: { words: string[]; no?: string; yes?: string; busy?: boolean; onYes: () => void; onNo: () => void }) {
  const id = useId();
  const root = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => root.current?.querySelector<HTMLElement>("[data-key=no]")?.focus(), []);
  return (
    <div
      ref={root}
      class="f-sure"
      role="group"
      aria-labelledby={`${id}-ask`}
      onKeyDown={(e) => {
        if (e.key !== "Escape") return;
        e.stopPropagation();
        props.onNo();
      }}
    >
      <p id={`${id}-ask`}>{props.words.join(" ")}</p>
      <Button data-key="no" aria-describedby={`${id}-ask`} onClick={props.onNo}>
        {props.no ?? "Keep it as it is"}
      </Button>
      <Button data-key="yes" busy={props.busy} onClick={props.onYes}>
        {props.yes ?? "Yes, change it"}
      </Button>
    </div>
  );
}
