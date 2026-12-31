import type { ComponentChildren } from "preact";
import { useId, useLayoutEffect, useRef } from "preact/hooks";

import { Button } from "../kit/Button";
import { Icon } from "../kit/Icon";
import "../kit/tone.css";
import "./settings.css";

export type RowProps = {
  /** What happens, in words. Never the key. */
  label: string;
  about?: ComponentChildren;
  /** It is on its way to the file. */
  busy?: boolean;
  /** Just saved. */
  onUndo?: () => void;
  /** It is changed here. to is what a reset brings back. */
  reset?: { to: string; onReset: () => void };
  /** The value is the person's own default. */
  yours?: boolean;
  /** What is wrong, in the daemon's words, and a key that may settle it. */
  error?: string;
  fix?: ComponentChildren;
  /** Why it changes nothing now. */
  idle?: string;
  notes?: string[];
  /** What to agree to before it is saved. */
  ask?: { words: string[]; onYes: () => void; onNo: () => void };
  /** A wide control stands under the label. */
  stack?: boolean;
  /** The control, given the id of the text that describes it. */
  children: (describedBy: string | undefined) => ComponentChildren;
  "data-setting"?: string;
};

const CONTROL = ".ctl :is(input, textarea, button):not(:disabled)";

/**
 * SettingRow is one setting: what it does, its control, and how it stands.
 * What is pressed here often goes with its press, so the focus moves on to
 * what took its place.
 */
export function SettingRow(props: RowProps) {
  const id = useId();
  const row = useRef<HTMLLIElement>(null);
  const last = useRef<HTMLElement | null>(null);
  const { error, idle, notes = [], ask } = props;
  const described = !!(error || idle || notes.length);

  useLayoutEffect(() => {
    if (ask) row.current?.querySelector<HTMLElement>("[data-key=no]")?.focus();
  }, [!!ask]);
  useLayoutEffect(() => {
    const gone = last.current;
    if (!gone || gone.isConnected) return;
    last.current = null;
    if (document.activeElement && document.activeElement !== document.body) return;
    const next = gone.dataset.key === "reset" && row.current?.querySelector<HTMLElement>("[data-key=undo]");
    // of a choice the picked one, which is where Tab would land too
    (next || row.current?.querySelector<HTMLElement>(".ctl :is(input:checked, [aria-pressed=true]):not(:disabled)") || row.current?.querySelector<HTMLElement>(CONTROL))?.focus();
  });

  return (
    <li
      ref={row}
      class={`f-set${props.stack ? " stack" : ""}${idle ? " off" : ""}`}
      data-setting={props["data-setting"]}
      aria-busy={props.busy || undefined}
      onFocusIn={(e) => (last.current = e.target as HTMLElement)}
      onFocusOut={(e) => {
        const left = e.target as HTMLElement;
        // one that is taken off the page is left too
        setTimeout(() => left.isConnected && last.current === left && (last.current = null));
      }}
    >
      <div class="what">
        <b>{props.label}</b>
        {props.about && <span>{props.about}</span>}
      </div>
      <div class="ctl">
        {props.children(described ? `${id}-said` : undefined)}
        {described && (
          <div id={`${id}-said`} class="said">
            {error && (
              <p class="f-bad">
                <Icon name="cross" size={14} />
                <span>{error}</span>
              </p>
            )}
            {idle && <p class="f-muted">{idle}</p>}
            {notes.map((n) => (
              <p key={n} class="f-muted">
                {n}
              </p>
            ))}
          </div>
        )}
        {props.fix && <div class="fix">{props.fix}</div>}
      </div>
      <div class="src">
        {props.onUndo ? (
          <>
            <span class="f-ok">
              <Icon name="check" size={14} />
              Saved
            </span>
            <button type="button" class="f-setkey" data-key="undo" aria-label={`Undo ${props.label}`} onClick={props.onUndo}>
              Undo
            </button>
          </>
        ) : props.reset ? (
          <button type="button" class="f-setkey" data-key="reset" title={`Back to ${props.reset.to}`} aria-label={`Reset ${props.label} to ${props.reset.to}`} onClick={props.reset.onReset}>
            Reset
          </button>
        ) : (
          props.yours && <span class="f-muted">Your default</span>
        )}
      </div>
      {ask && (
        <div
          class="sure"
          role="group"
          aria-labelledby={`${id}-ask`}
          onKeyDown={(e) => {
            if (e.key !== "Escape") return;
            e.stopPropagation();
            ask.onNo();
          }}
        >
          <p id={`${id}-ask`}>{ask.words.join(" ")}</p>
          <Button data-key="no" aria-describedby={`${id}-ask`} onClick={ask.onNo}>
            Keep it as it is
          </Button>
          <Button data-key="yes" onClick={ask.onYes}>
            Yes, change it
          </Button>
        </div>
      )}
    </li>
  );
}
