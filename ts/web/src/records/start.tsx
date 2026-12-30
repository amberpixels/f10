import type { MessageInitShape } from "@bufbuild/protobuf";
import { useEffect, useRef, useState } from "preact/hooks";

import type { StartExplainRequestSchema } from "../../../gen/f10/v1/explains_pb";
import type { Record } from "../../../gen/f10/v1/records_pb";
import { useAction } from "../action";
import { P, type Refusal } from "../api";
import { ago } from "../format";
import { Button, KeyLink } from "../kit/Button";
import { Field } from "../kit/Field";
import { Notice } from "../kit/Notice";
import { navigate } from "../router";
import { caller, can } from "../session";
import { api, hrefTo } from "../store";
import { useUnsent } from "../unsent";

export type ExplainSubject = NonNullable<MessageInitShape<typeof StartExplainRequestSchema>["subject"]>;

/** mayExplain says the token may start an explain and see how it goes. */
export const mayExplain = () => [P.explain, P.explainRuns, P.getRecord].every((p) => can(caller.value, p));

export const runHref = (project: string, run: string) => hrefTo(project, { page: "run", run });

export type Starting = {
  busy: boolean;
  error: Refusal | null;
  /** A saved explain that still answers, offered in place of a run. */
  current: Record | null;
  start: (subject: ExplainSubject, asked?: string, again?: boolean) => void;
  again: () => void;
};

/** useExplain starts an explain and opens its page. taken runs once the daemon has it, before the page changes. */
export function useExplain(project: string, taken?: () => void): Starting {
  const [current, setCurrent] = useState<Record | null>(null);
  const { busy, error, run } = useAction();
  const last = useRef<{ subject: ExplainSubject; asked: string } | null>(null);
  const here = useRef(true);
  useEffect(() => () => void (here.current = false), []);
  const start: Starting["start"] = (subject, asked = "", again = false) => {
    if (busy) return;
    last.current = { subject, asked };
    setCurrent(null);
    void run(async () => {
      const res = await api.explains.startExplain({ project, subject, asked, again });
      // the person went on to another page, and the run shows on Explains
      if (!here.current) return "";
      if (res.current) setCurrent(res.current);
      else if (res.run) {
        taken?.();
        navigate(runHref(project, res.run.id) ?? "/");
      }
      return "";
    });
  };
  return { busy, error, current, start, again: () => last.current && start(last.current.subject, last.current.asked, true) };
}

/** Started is what a start answered when it opened no page: a saved explain to read first, or why it was refused. */
export function Started({ of, project }: { of: Starting; project: string }) {
  if (of.error)
    return (
      <Notice tone="bad" fix={of.error.fix}>
        {of.error.reason}
      </Notice>
    );
  if (!of.current) return null;
  return (
    <Notice
      action={
        <span class="f-paces">
          <KeyLink href={hrefTo(project, { page: "explain", name: of.current.name })}>Open it</KeyLink>
          <Button kind="quiet" onClick={of.again}>
            Explain it again
          </Button>
        </span>
      }
    >
      It was explained {ago(of.current.written)}, and nothing has changed since.
    </Notice>
  );
}

/** ExplainKey is the key that explains what it stands beside. */
export function ExplainKey(props: { project: string; subject: ExplainSubject; label?: string; name?: string; quiet?: boolean }) {
  const { project, subject, label = "Explain this", name, quiet } = props;
  const starting = useExplain(project);
  if (!mayExplain()) return null;
  return (
    <>
      <Button
        kind={quiet ? "quiet" : undefined}
        aria-label={name && !starting.busy ? `${label} ${name}` : undefined}
        busy={starting.busy}
        busyLabel="Starting"
        onClick={() => starting.start(subject)}
      >
        {label}
      </Button>
      <Started of={starting} project={project} />
    </>
  );
}

/** ExplainForm takes anything that has no page of its own: a concept, a path, a symbol. */
export function ExplainForm({ project }: { project: string }) {
  const [what, setWhat] = useState("");
  const [asked, setAsked] = useState("");
  const starting = useExplain(project, () => {
    setWhat("");
    setAsked("");
  });
  useUnsent(!!(what.trim() || asked.trim()));
  return (
    <form
      class="f-explain-form"
      aria-label="Explain something"
      onSubmit={(e) => {
        e.preventDefault();
        if (what.trim()) starting.start({ case: "text", value: what.trim() }, asked.trim());
      }}
    >
      <Field
        label="What to explain"
        hint="A concept, a path, a symbol, a task or a PR such as #12."
        value={what}
        disabled={starting.busy}
        onInput={setWhat}
      />
      <Field label="What you want to know (optional)" value={asked} disabled={starting.busy} onInput={setAsked} />
      <Button type="submit" size="large" busy={starting.busy} busyLabel="Starting" disabled={!starting.busy && !what.trim()}>
        Explain
      </Button>
      <Started of={starting} project={project} />
    </form>
  );
}
