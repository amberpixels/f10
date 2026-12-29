import type { ComponentChildren } from "preact";
import { useEffect, useRef, useState } from "preact/hooks";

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

/**
 * Panel is the one panel of every state before the app opens. A new title
 * takes the focus when nothing holds it, which is where a pressed button that
 * went with its state leaves it, so a screen reader hears the change.
 */
function Panel(props: { title: string; children: ComponentChildren }) {
  const title = useRef<HTMLHeadingElement>(null);
  const said = useRef(props.title);
  useEffect(() => {
    if (said.current !== props.title && document.activeElement === document.body) title.current?.focus();
    said.current = props.title;
  }, [props.title]);
  return (
    <main class="f-signin">
      <div class="box">
        <Brand />
        <div aria-live="polite">
          <h1 ref={title} tabIndex={-1}>
            {props.title}
          </h1>
        </div>
        {props.children}
      </div>
    </main>
  );
}

/** A sign-in under way, or one that got no answer. link says it is a dashboard link's, not the stored token's. */
export type Attempt = { link: boolean; failed: string; busy: boolean; onRetry: () => void };

/**
 * SignIn is every state before the app opens: the attempt while there is
 * one, else a device token's form, or on f10's own machine the command that
 * signs in. note is why a link did not.
 */
export function SignIn(props: { attempt?: Attempt; note?: string; local?: boolean }) {
  const { attempt: a, note } = props;
  if (a?.failed) {
    return (
      <Panel title="f10 did not answer">
        <Notice tone="bad" fix="Check that its daemon runs, then try again.">
          {sentence(a.failed)}.
        </Notice>
        {/* it stays through a retry, so it keeps the focus */}
        <Button kind="primary" size="large" busy={a.busy} busyLabel="Trying again" onClick={a.onRetry}>
          Try again
        </Button>
      </Panel>
    );
  }
  if (a) {
    return (
      <Panel title={a.link ? "Signing in" : "Connecting"}>
        <p class="f-muted">{a.link ? "Checking the link that opened this page." : "Asking f10 whether you are still signed in."}</p>
      </Panel>
    );
  }
  const local = props.local ?? loopback();
  const ended = local ? "Your session has ended." : "You were signed out: f10 no longer takes this device's token.";
  const why = note ? `${sentence(note)}.` : dropped.value && ended;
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
