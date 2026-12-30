import { useState } from "preact/hooks";

import { useAction } from "../action";
import { Button } from "../kit/Button";
import { Notice } from "../kit/Notice";
import { MentionField } from "./MentionField";
import "./messagebox.css";

/** MessageBox sends an agent a line. The page holds the text, so that it can outlive the box. send answers what to say once it was taken. */
export function MessageBox(props: {
  label: string;
  /** Whose tasks an @ finds. */
  project: string;
  placeholder: string;
  value: string;
  onInput: (text: string) => void;
  multiline?: boolean;
  /** Why nothing can be sent now. What was typed stays. */
  held?: string;
  send: (text: string) => Promise<string>;
}) {
  const { label, project, placeholder, value, onInput, multiline, held, send } = props;
  const [done, setDone] = useState("");
  const { busy, error, run } = useAction(setDone);
  return (
    <form
      class="f-send"
      onSubmit={(e) => {
        e.preventDefault();
        if (busy || held || !value.trim()) return;
        setDone("");
        void run(() => send(value));
      }}
    >
      <MentionField project={project} label={label} hideLabel placeholder={placeholder} value={value} onInput={onInput} multiline={multiline} hint={held} />
      <Button size="large" type="submit" busy={busy} busyLabel="Sending" disabled={!busy && (!value.trim() || !!held)}>
        Send
      </Button>
      {error && (
        <Notice tone="bad" fix={error.fix}>
          {error.reason}
        </Notice>
      )}
      {done && !error && <Notice tone="ok">{done}</Notice>}
    </form>
  );
}
