import { useState } from "preact/hooks";

import { message } from "../api";
import { keepToken, loopback } from "../session";
import { api } from "../store";

/** LocalLogin is the login screen on the daemon's local listener: its token
 * lives in the daemon's memory, so the way in is the command, not a paste. */
export function LocalLogin({ note }: { note?: string }) {
  return (
    <main class="login">
      <div class="card">
        <h1>f10</h1>
        <p>
          Run <code>f10 dashboard</code> in a terminal to open this page signed in.
        </p>
        <p class="muted small">
          The session ends when the daemon restarts, which every f10 update does, and a link from the command works
          once.
        </p>
        {note && <p class="error small">{note}</p>}
      </div>
    </main>
  );
}

export function Login(props: { note?: string; local?: boolean }) {
  if (props.local ?? loopback()) return <LocalLogin note={props.note} />;
  return <TokenLogin />;
}

function TokenLogin() {
  const [value, setValue] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function submit(e: Event) {
    e.preventDefault();
    const t = value.trim();
    if (!t) return;
    setBusy(true);
    setError("");
    try {
      // the token is kept only once the daemon accepts it
      const res = await api.daemon.hello({}, { headers: { Authorization: `Bearer ${t}` } });
      if (!res.caller) throw new Error("the daemon did not say who this token is");
      keepToken(t, res.caller);
    } catch (err) {
      setError(message(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <main class="login">
      <form onSubmit={submit} class="card">
        <h1>f10</h1>
        <p class="muted">
          Paste a device token. Make one on the machine with{" "}
          <code>f10 remote token add &lt;name&gt; --scope read,answer</code>.
        </p>
        <label>
          Device token
          <input
            type="password"
            autocomplete="current-password"
            value={value}
            onInput={(e) => setValue((e.target as HTMLInputElement).value)}
            placeholder="f10_…"
            required
          />
        </label>
        {error && <p class="error">{error}</p>}
        <button type="submit" disabled={busy}>
          {busy ? "Checking…" : "Sign in"}
        </button>
      </form>
    </main>
  );
}
