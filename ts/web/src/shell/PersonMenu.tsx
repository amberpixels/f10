import { mergeProps } from "@zag-js/preact";
import { useEffect, useRef, useState } from "preact/hooks";

import type { FollowedSource } from "../../../gen/f10/v1/events_pb";
import { P } from "../api";
import { ago } from "../format";
import { Button } from "../kit/Button";
import { Icon } from "../kit/Icon";
import { Popover } from "../kit/Popover";
import { Tooltip } from "../kit/Tooltip";
import { enableNotifications, notifyState } from "../notify";
import { forgetOpened } from "../opened";
import { caller, can, forgetToken } from "../session";
import { failing, live, sources } from "../store";
import { allKeysOpen } from "./keys";
import "./personmenu.css";
import { afterClosed } from "./surface";

/** readLine says when each source of the project last answered, such as "Host read 1 min ago, tracker just now". */
export function readLine(list: FollowedSource[], now = Date.now()): string {
  const said = list.map((s) => {
    if (failing(s)) return `${s.name} not read`;
    return s.answeredAt ? `${s.name} read ${ago(s.answeredAt, now)}` : "";
  });
  const line = said.filter(Boolean).join(", ");
  return line.charAt(0).toUpperCase() + line.slice(1);
}

const TICK_MS = 30_000;

/** SourcesLine says when the host and the tracker were read, and keeps the time right. */
function SourcesLine() {
  const [now, setNow] = useState(Date.now());
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), TICK_MS);
    return () => clearInterval(t);
  }, []);
  // an answer newer than the last tick is just now, never ahead of the clock
  const line = readLine(sources.value, Math.max(now, Date.now()));
  return line ? <p class="f-muted">{line}.</p> : null;
}

const WORDS = { live: "Live", connecting: "Connecting", down: "Not live" };

/** liveWord says whether the page changes by itself. */
export function liveWord(): string {
  return can(caller.value, P.events) ? WORDS[live.value] : "Not live";
}

const NOTIFY: Record<string, string> = {
  granted: "Notifications are on.",
  denied: "This browser blocks notifications. Allow them in its settings for this page.",
};

/** signOut leaves nothing here of what the person opened. A token the daemon drops is no sign-out: the same person comes back. */
function signOut() {
  forgetOpened();
  forgetToken();
}

/** Session is what has no page of its own: the stream, the sources, who is signed in, notifications, the shortcuts and the way out. */
export function Session({ onKeys }: { onKeys: () => void }) {
  const c = caller.value;
  return (
    <div class="f-session">
      <p>
        {liveWord()}.{" "}
        {can(c, P.events)
          ? live.value === "live"
            ? "This page changes by itself."
            : "The page shows what it last read."
          : "This device's token may not follow changes. Reload to see them."}
      </p>
      <SourcesLine />
      <p>{c?.local ? "Signed in on this machine." : `Signed in as ${c?.token}.`}</p>
      {NOTIFY[notifyState.value] && <p>{NOTIFY[notifyState.value]}</p>}
      <div class="acts">
        {notifyState.value === "default" && <Button onClick={() => void enableNotifications()}>Notify me</Button>}
        <Button onClick={onKeys}>All shortcuts</Button>
        <Button onClick={signOut}>Sign out</Button>
      </div>
    </div>
  );
}

/** PersonMenu ends the top bar: the session behind one key. */
export function PersonMenu() {
  const [open, setOpen] = useState(false);
  const key = useRef<HTMLButtonElement>(null);
  return (
    <Popover
      label="You and this session"
      open={open}
      onOpenChange={setOpen}
      trigger={(props) => (
        <Tooltip text="You and this session" triggerId={props.id as string | undefined} off={open} repeatsLabel>
          {(tip) => (
            <button type="button" {...mergeProps(tip, props as Record<string, unknown>)} ref={key} class="tool person" aria-label="You and this session">
              <Icon name="person" size={18} />
            </button>
          )}
        </Tooltip>
      )}
    >
      <Session
        onKeys={() => {
          setOpen(false);
          // so that closing what opens gives the focus back here
          key.current?.focus();
          afterClosed(() => (allKeysOpen.value = true));
        }}
      />
    </Popover>
  );
}
