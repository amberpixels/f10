import { P } from "../api";
import { Button } from "../kit/Button";
import { Icon } from "../kit/Icon";
import { Popover } from "../kit/Popover";
import { enableNotifications, notifyState } from "../notify";
import { forgetOpened } from "../opened";
import { caller, can, forgetToken } from "../session";
import { live } from "../store";
import "./livestate.css";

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

/** Session is what has no page of its own: the stream, who is signed in, notifications and the way out. */
export function Session() {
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
      <p>{c?.local ? "Signed in on this machine." : `Signed in as ${c?.token}.`}</p>
      {NOTIFY[notifyState.value] && <p>{NOTIFY[notifyState.value]}</p>}
      <div class="acts">
        {notifyState.value === "default" && <Button onClick={() => void enableNotifications()}>Notify me</Button>}
        <Button onClick={signOut}>Sign out</Button>
      </div>
    </div>
  );
}

/** LiveState ends the band: one word, and the session behind it. */
export function LiveState() {
  return (
    <Popover
      label="Session"
      trigger={(props) => (
        <button type="button" {...props} class="f-live" aria-label={`${liveWord()}. Session`}>
          {liveWord()}
          <Icon name="down" size={14} />
        </button>
      )}
    >
      <Session />
    </Popover>
  );
}
