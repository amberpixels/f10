import { useEffect, useState } from "preact/hooks";

import { type ExplainRun, ExplainState } from "../../../gen/f10/v1/explains_pb";
import { P } from "../api";
import { Button } from "../kit/Button";
import { Notice } from "../kit/Notice";
import { caller, can } from "../session";
import { api } from "../store";
import { MessageBox } from "../task/MessageBox";
import { useUnsent } from "../unsent";
import { endWords, type ExplainRuns, isRunning, since } from "./runs";
import { StopKey } from "./StopKey";

/** An Ask is what a question needs of the page: the explain it is about, and the project's runs. */
export type Ask = { project: string; name: string; runs: ExplainRuns };

const mayAsk = () => can(caller.value, P.askExplain) && can(caller.value, P.explainRuns);

/** Answering is each question under beat n that has no answer yet, asked here or on another device. */
export function Answering({ ask, n }: { ask: Ask; n: number }) {
  const waiting = (ask.runs.runs ?? []).filter((r) => r.record === ask.name && r.question && r.beat === n && isRunning(r));
  return (
    <>
      {waiting.map((r) => (
        <div key={r.id} class="f-asked" role="status">
          <b>
            <span class="f-sr">Question: </span>
            {r.question}
          </b>
          <span class="f-paces">
            <span class="f-small f-muted">Answering {since(r)}</span>
            <StopKey project={ask.project} run={r.id} done={ask.runs.again} />
          </span>
        </div>
      ))}
    </>
  );
}

/**
 * AskBox asks about beat n, or with 0 about the whole explain. What was typed
 * stays until its answer is saved, so a run that fails gives it back.
 */
export function AskBox({ ask, n }: { ask: Ask; n: number }) {
  const [open, setOpen] = useState(n === 0);
  const [text, setText] = useState("");
  const [sent, setSent] = useState<ExplainRun | null>(null);
  const own = sent && (ask.runs.runs?.find((r) => r.id === sent.id) ?? sent);
  const waits = !!own && isRunning(own);
  const answered = own?.state === ExplainState.DONE;
  useUnsent(!!text.trim() && !waits);
  useEffect(() => {
    if (!answered) return;
    setSent(null);
    setText("");
    if (n) setOpen(false);
  }, [answered]);

  // the question stands under its beat while its answer is made
  if (!mayAsk() || waits || answered) return null;
  if (!open)
    return (
      <div>
        <Button kind="quiet" onClick={() => setOpen(true)}>
          Ask about this
        </Button>
      </div>
    );
  return (
    <div class="f-ask">
      {own && <Notice tone={own.state === ExplainState.STOPPED ? undefined : "bad"}>{endWords(own)}.</Notice>}
      <MessageBox
        label={n ? `Ask about part ${n}` : "Ask about the whole of it"}
        placeholder={n ? "Ask about this part" : "Ask about the whole of it"}
        value={text}
        onInput={setText}
        send={async (question) => {
          const { run } = await api.explains.askExplain({ project: ask.project, name: ask.name, beat: n, question: question.trim() });
          setSent(run ?? null);
          await ask.runs.again();
          return "";
        }}
      />
    </div>
  );
}
