import { Code, ConnectError } from "@connectrpc/connect";
import { useEffect, useRef, useState } from "preact/hooks";

import { message } from "../api";
import { Button } from "../kit/Button";
import { Log } from "../kit/Log";
import { Notice } from "../kit/Notice";
import { appendLog, type Picked } from "../servers";
import { api } from "../store";
import { cap } from "../task/progress";
import "./serverlog.css";

/** LOG_RETRY_MS is how long a followed log waits before it asks again. */
export const LOG_RETRY_MS = 2000;

/** logRefused reports an answer that asking again would not change. */
export function logRefused(e: unknown): boolean {
  const code = ConnectError.from(e).code;
  return [Code.NotFound, Code.InvalidArgument, Code.PermissionDenied, Code.Unauthenticated, Code.Unimplemented].includes(code);
}

/**
 * ServerLog follows one server's log. run is the server's run as the list
 * has it: a log refused before the first start is asked for again once
 * there is one. Give it a key per server.
 */
export function ServerLog({ project, picked, run, back }: { project: string; picked: Picked; run: string; back: () => void }) {
  const { task, service } = picked;
  const [text, setText] = useState("");
  const [error, setError] = useState("");
  const [asked, setAsked] = useState(0);
  const listed = useRef(run);
  listed.current = run;
  /** The run the list had when the log was refused, null while it is not. */
  const refusedAt = useRef<string | null>(null);

  useEffect(() => {
    const ctl = new AbortController();
    refusedAt.current = null;
    setText("");
    setError("");
    void (async () => {
      // where the log stood, so a stream that breaks goes on from there
      let run = "";
      let offset = 0n;
      while (!ctl.signal.aborted) {
        try {
          const stream = api.services.watchServiceLogs(
            { project, task, service, tail: run ? 0 : 500, follow: true, run, offset },
            { signal: ctl.signal },
          );
          for await (const piece of stream) {
            setError("");
            setText((was) => appendLog(was, piece.text));
            run = piece.run;
            offset = piece.offset;
          }
        } catch (e) {
          if (ctl.signal.aborted) return;
          setError(message(e));
          // a refusal stays refused. A daemon that went away comes back, and the server never stopped
          if (logRefused(e)) {
            refusedAt.current = listed.current;
            return;
          }
        }
        await new Promise((r) => setTimeout(r, LOG_RETRY_MS));
      }
    })();
    return () => ctl.abort();
  }, [project, task, service, asked]);

  useEffect(() => {
    if (refusedAt.current !== null && run && run !== refusedAt.current) setAsked((n) => n + 1);
  }, [run]);

  const title = `Log of ${service}, ${task || "shared by every task"}`;
  return (
    <section class="f-serverlog" data-log={service}>
      <span class="back">
        <Button icon="left" onClick={back}>
          All servers
        </Button>
      </span>
      <h2 tabIndex={-1}>{title}</h2>
      {error && <Notice tone="bad">{cap(error)}</Notice>}
      <Log label={title} text={text} empty={error ? "" : undefined} />
      <p>Follows the end while you are at the end.</p>
    </section>
  );
}
