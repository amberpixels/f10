import type { ComponentChildren } from "preact";
import { useState } from "preact/hooks";

import { message, unauthenticated } from "../api";
import { Button } from "../kit/Button";
import { Field } from "../kit/Field";
import { Log } from "../kit/Log";
import { Notice } from "../kit/Notice";
import "../kit/tone.css";
import { dropped, keepToken, loopback } from "../session";
import { api } from "../store";
import { Brand } from "./Brand";
import "./signin.css";

const sentence = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);

/** Panel is the one panel of every state before the app opens. Its title is announced as it changes. */
function Panel(props: { title: string; children: ComponentChildren }) {
  return (
    <main class="f-signin">
      <div class="box">
        <Brand />
        <div aria-live="polite">
          <h1>{props.title}</h1>
        </div>
        {props.children}
      </div>
    </main>
  );
}

/** Waiting is a sign-in under way, or one that got no answer. The button stays through a retry, so it keeps the focus. */
export function Waiting(props: { link: boolean; failed: string; busy: boolean; onRetry: () => void }) {
  if (!props.failed) {
    return props.link ? (
      <Panel title="Signing in">
        <p class="f-muted">Checking the link that opened this page.</p>
      </Panel>
    ) : (
      <Panel title="Connecting">
        <p class="f-muted">Asking f10 whether you are still signed in.</p>
      </Panel>
    );
  }
  return (
    <Panel title="f10 did not answer">
      <Notice tone="bad" fix="Check that its daemon runs, then try again.">
        {sentence(props.failed)}.
      </Notice>
      <Button kind="primary" size="large" busy={props.busy} busyLabel="Trying again" onClick={props.onRetry}>
        Try again
      </Button>
    </Panel>
  );
}

/** SignIn asks for a device token, or on f10's own machine names the command that signs in. note is why a link did not. */
export function SignIn(props: { note?: string; local?: boolean }) {
  const local = props.local ?? loopback();
  const ended = local ? "Your session has ended." : "You were signed out: f10 no longer takes this device's token.";
  const why = props.note ? `${sentence(props.note)}.` : dropped.value && ended;
  return (
    <Panel title="Sign in">
      {why && <Notice tone="warn">{why}</Notice>}
      {local ? <Command /> : <TokenForm />}
    </Panel>
  );
}

/** The local listener's token lives in the daemon's memory, so the way in is the command, not a paste. */
function Command() {
  return (
    <>
      <p class="f-muted">Run this in a terminal. It opens this page signed in.</p>
      <Log label="Command" text="f10 dashboard" />
      <p class="f-muted">
        The session ends when the daemon restarts, which every f10 update does. A link from the command works once.
      </p>
    </>
  );
}

function TokenForm() {
  const [value, setValue] = useState("");
  const [refused, setRefused] = useState("");
  const [failed, setFailed] = useState("");
  const [busy, setBusy] = useState(false);

  async function submit(e: Event) {
    e.preventDefault();
    const t = value.trim();
    // Enter submits too, whatever the button says
    if (!t || busy) return;
    setBusy(true);
    setRefused("");
    setFailed("");
    try {
      // the token is kept only once the daemon accepts it
      const res = await api.daemon.hello({}, { headers: { Authorization: `Bearer ${t}` } });
      if (!res.caller) throw new Error("the daemon did not say who this token is");
      keepToken(t, res.caller);
    } catch (err) {
      if (unauthenticated(err)) setRefused(`${sentence(message(err))}. Make another one with the command above.`);
      else setFailed(message(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <p class="f-muted">On the machine that runs f10, make a token for this device, then paste it here.</p>
      <Log label="Command" text="f10 remote token add <name> --scope read,answer" />
      <form onSubmit={submit}>
        <Field
          label="Device token"
          type="password"
          autocomplete="current-password"
          placeholder="f10_"
          required
          value={value}
          error={refused}
          onInput={(v) => {
            setValue(v);
            setRefused("");
          }}
        />
        <Button type="submit" kind="primary" size="large" busy={busy} busyLabel="Checking">
          Sign in
        </Button>
        {failed && (
          <Notice tone="bad" fix="Check that its daemon runs, then try again.">
            f10 did not answer: {failed}.
          </Notice>
        )}
      </form>
    </>
  );
}
