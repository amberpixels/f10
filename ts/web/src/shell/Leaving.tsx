import { useEffect, useRef } from "preact/hooks";

import { Button } from "../kit/Button";
import { Icon } from "../kit/Icon";
import { atStake, type Held, leaveAnyway, leaving } from "../unsent";
import "./leaving.css";
import { closePanel, closing, panel, panelStake } from "./panels";

const BUSY = "Still working.";

/** Question asks before something is lost. It takes the focus, and gives it back when it goes. */
function Question(props: { text: string; go: string; onGo: () => void; onStay: () => void; escape?: boolean }) {
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const from = document.activeElement as HTMLElement | null;
    box.current?.querySelector<HTMLElement>("[data-stay]")?.focus();
    return () => {
      if (from?.isConnected) from.focus();
    };
  }, []);
  return (
    <div
      ref={box}
      class="f-leaving"
      role="alertdialog"
      aria-labelledby="f-leaving-text"
      onKeyDown={(e) => {
        if (props.escape && e.key === "Escape") props.onStay();
      }}
    >
      <Icon name="warn" class="f-warn" />
      <p id="f-leaving-text">{props.text}</p>
      <Button data-stay onClick={props.onStay}>
        Stay
      </Button>
      <Button kind="danger" onClick={props.onGo}>
        {props.go}
      </Button>
    </div>
  );
}

const leavingText = (what: Held) => (what === "answer" ? `${BUSY} Leaving hides the answer.` : "Your text is not sent. Leaving this page loses it.");

function LeavingQuestion({ escape }: { escape?: boolean }) {
  return <Question text={leavingText(atStake())} go="Leave anyway" onGo={leaveAnyway} onStay={() => (leaving.value = "")} escape={escape} />;
}

/** Leaving asks before a move loses what was typed and not sent. With a panel open the panel asks, because the page is out of reach. */
export function Leaving() {
  return leaving.value && !panel.value ? <LeavingQuestion escape /> : null;
}

/** PanelQuestion asks inside a panel, about leaving the page under it or about closing the panel alone. */
export function PanelQuestion() {
  if (leaving.value) return <LeavingQuestion key="leaving" />;
  if (!closing.value) return null;
  return (
    <Question
      key="closing"
      text={panelStake() === "answer" ? `${BUSY} Closing hides the answer.` : "Your text is not sent. Closing loses it."}
      go="Close anyway"
      onGo={closePanel}
      onStay={() => (closing.value = false)}
    />
  );
}
