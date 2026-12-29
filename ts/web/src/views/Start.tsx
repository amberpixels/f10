import { useState } from "preact/hooks";

import { message } from "../api";
import { api, refreshRuns } from "../store";
import { useUnsent } from "../unsent";

export function useForm() {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [done, setDone] = useState("");
  async function run(f: () => Promise<string>) {
    setBusy(true);
    setError("");
    setDone("");
    try {
      setDone(await f());
      void refreshRuns();
    } catch (e) {
      setError(message(e));
    } finally {
      setBusy(false);
    }
  }
  return { busy, error, done, run };
}

export function Forward(props: { root: string; task: string }) {
  const [text, setText] = useState("");
  const f = useForm();
  useUnsent(!!text.trim());
  return (
    <form
      class="card form"
      onSubmit={(e) => {
        e.preventDefault();
        void f.run(async () => {
          const r = await api.runs.forward({ project: props.root, task: props.task, text });
          setText("");
          return r.note ? `Sent. ${r.note}` : "Sent to the agent.";
        });
      }}
    >
      <label>
        Tell the agent
        <textarea
          value={text}
          rows={3}
          onInput={(e) => setText((e.target as HTMLTextAreaElement).value)}
          placeholder={`/f10:ship ${props.task}, or a note`}
          required
        />
      </label>
      {f.error && <p class="error">{f.error}</p>}
      {f.done && <p class="ok">{f.done}</p>}
      <button type="submit" disabled={f.busy || !text.trim()}>
        {f.busy ? "Sending…" : "Send"}
      </button>
    </form>
  );
}
