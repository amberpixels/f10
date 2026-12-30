import { useEffect, useState } from "preact/hooks";

import { type ExplainRun, ExplainState } from "../../../gen/f10/v1/explains_pb";
import { useAction } from "../action";
import { P } from "../api";
import { Button } from "../kit/Button";
import { Notice } from "../kit/Notice";
import { caller, can } from "../session";
import { api } from "../store";
import { LinkedText } from "../task/Document";
import { MessageBox } from "../task/MessageBox";
import { endWords, type ExplainRuns, isRunning, lostQuestions, since } from "./runs";
import { StopKey } from "./StopKey";

/**
 * An Ask is what a question needs of the page: the explain it is about, the
 * project's runs, and what is typed under each beat. The page holds the text,
 * since a beat that Back takes away would lose it.
 */
export type Ask = { project: string; name: string; runs: ExplainRuns; typed: Record<number, string>; type: (n: number, text: string) => void };

const mayAsk = () => can(caller.value, P.askExplain) && can(caller.value, P.explainRuns);

const send = async (ask: Ask, n: number, question: string) => {
  const { run } = await api.explains.askExplain({ project: ask.project, name: ask.name, beat: n, question });
  await ask.runs.again();
  return run;
};

/** Answering is each question under beat n with no answer: one being answered, and one that failed, asked here or on another device. */
export function Answering({ ask, n }: { ask: Ask; n: number }) {
  const waiting = (ask.runs.runs ?? []).filter((r) => r.record === ask.name && r.question && r.beat === n && isRunning(r));
  const lost = lostQuestions(ask.runs.runs, ask.name).filter((r) => r.beat === n);
  return (
    <>
      {[...lost, ...waiting].map((r) => (
        <div key={r.id} class="f-asked" role="status">
          <b>
            <span class="f-sr">Question: </span>
            <LinkedText text={r.question} />
          </b>
          {isRunning(r) ? (
            <span class="f-paces">
              <span class="f-small f-muted">Answering {since(r)}</span>
              <StopKey project={ask.project} run={r.id} done={ask.runs.again} />
            </span>
          ) : (
            <Lost ask={ask} run={r} />
          )}
        </div>
      ))}
    </>
  );
}

/** Lost says why a question got no answer, and asks it again. */
function Lost({ ask, run }: { ask: Ask; run: ExplainRun }) {
  const { busy, error, run: act } = useAction();
  const again = async () => {
    await send(ask, run.whole ? 0 : run.beat, run.question);
    return "";
  };
  return (
    <>
      <Notice
        tone="bad"
        action={
          mayAsk() && (
            <Button busy={busy} busyLabel="Asking" onClick={() => void act(again)}>
              Ask again
            </Button>
          )
        }
      >
        {endWords(run)}.
      </Notice>
      {error && <Notice tone="bad">{error.reason}</Notice>}
    </>
  );
}

/** AskBox asks about beat n, or with 0 about the whole explain. A question that was stopped comes back to its box. */
export function AskBox({ ask, n }: { ask: Ask; n: number }) {
  const text = ask.typed[n] ?? "";
  const [open, setOpen] = useState(n === 0 || !!text);
  const [sent, setSent] = useState<ExplainRun | null>(null);
  const own = sent && (ask.runs.runs?.find((r) => r.id === sent.id) ?? sent);
  const waits = !!own && isRunning(own);
  useEffect(() => {
    if (!own || waits) return;
    setSent(null);
    if (own.state === ExplainState.STOPPED) ask.type(n, own.question);
    else if (n) setOpen(false);
  }, [own?.state]);

  // the question stands under its beat while its answer is made
  if (!mayAsk() || waits) return null;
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
      <MessageBox
        label={n ? `Ask about part ${n}` : "Ask about the whole of it"}
        placeholder={n ? "Ask about this part" : "Ask about the whole of it"}
        value={text}
        project={ask.project}
        onInput={(typed) => ask.type(n, typed)}
        send={async (question) => {
          setSent((await send(ask, n, question.trim())) ?? null);
          ask.type(n, "");
          return "";
        }}
      />
    </div>
  );
}
