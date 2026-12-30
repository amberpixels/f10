import { useEffect, useRef, useState } from "preact/hooks";

import { AuditFrom, type GetAuditWindowResponse } from "../../../gen/f10/v1/records_pb";
import { message, P, refusal, type Refusal } from "../api";
import { Button } from "../kit/Button";
import { DateField } from "../kit/DateField";
import { Field } from "../kit/Field";
import { Fold } from "../kit/Fold";
import { Notice } from "../kit/Notice";
import { OptionGroup } from "../kit/OptionGroup";
import { href } from "../router";
import { caller, can } from "../session";
import { AUDIT, windowWords } from "../skills";
import { api, refreshSkills, skillsOf } from "../store";
import { TaskLink } from "../task/links";
import { Answer, Notes, Refused } from "./Answer";
import { usePanelHeld } from "./panels";

const WINDOWS = [
  { value: "last", label: "Since the last audit", hint: "From where it ended, or from the last tag when there is none" },
  { value: "ref", label: "Since a ref", hint: "A tag, a branch or a commit" },
  { value: "date", label: "Since a date" },
  { value: "all", label: "Everything", hint: "The whole code, with the newest 300 commits as its history" },
];

/** How long a choice rests before what it holds is read, which runs git over the window. */
const REST_MS = 300;

const count = (n: number, one: string) => `${n} ${n === 1 ? one : `${one}s`}`;

/** fromWords says where a window starts, and how that was found. */
export function fromWords(w: Pick<GetAuditWindowResponse, "from" | "start" | "base">): string {
  const sha = w.base.slice(0, 7);
  switch (w.from) {
    case AuditFrom.LAST_AUDIT:
      return `Starts where the last audit ended, at ${sha}`;
    case AuditFrom.LAST_TAG:
      return `Starts at the last tag, ${w.start}`;
    case AuditFrom.REF:
      return `Starts at ${w.start}${sha && !w.start.startsWith(sha) ? `, which is ${sha}` : ""}`;
    case AuditFrom.DATE:
      return sha ? `Starts before ${w.start}, at ${sha}` : `Nothing is older than ${w.start}, so it takes everything`;
  }
  return "Takes everything";
}

/** Held is what a window holds, before anything is started. */
function Held({ got, project }: { got: GetAuditWindowResponse; project: string }) {
  const moreTasks = got.tasksTotal - got.tasks.length;
  const moreAreas = got.areasTotal - got.areas.length;
  return (
    <section aria-label="What the window holds" data-window>
      <p>
        <b>{[count(got.commits, "commit"), count(got.tasksTotal, "task"), got.upkeep > 0 && `${count(got.upkeep, "commit")} with no task`].filter(Boolean).join(", ")}</b>
      </p>
      <p class="f-muted">
        {fromWords(got)}, and ends at {got.head.slice(0, 7)}.
      </p>
      {got.note && <Notice tone="warn">{got.note.charAt(0).toUpperCase() + got.note.slice(1)}.</Notice>}
      {got.tasks.length > 0 && (
        <Fold summary={count(got.tasksTotal, "task")}>
          <ul>
            {got.tasks.map((t) => (
              <li key={t.id}>
                <TaskLink task={t} project={project} inline />
              </li>
            ))}
            {moreTasks > 0 && <li class="f-muted">and {moreTasks} more</li>}
          </ul>
        </Fold>
      )}
      {got.areas.length > 0 && (
        <Fold summary="Where most changed">
          <ul>
            {got.areas.map((a) => (
              <li key={a.dir}>
                {a.dir} <span class="f-muted">{`+${a.added} -${a.deleted} in ${count(a.commits, "commit")}`}</span>
              </li>
            ))}
            {moreAreas > 0 && <li class="f-muted">and {moreAreas} more</li>}
          </ul>
        </Fold>
      )}
      {got.pain.length > 0 && (
        <Fold summary="What was costly to change">
          <ul>
            {got.pain.map((l) => (
              <li key={l}>{l}</li>
            ))}
          </ul>
        </Fold>
      )}
    </section>
  );
}

/** RunAudit starts an audit: its window, what the window holds, then the key. */
export function RunAudit({ project }: { project: string }) {
  const [how, setHow] = useState("last");
  const [ref, setRef] = useState("");
  const [date, setDate] = useState("");
  const [got, setGot] = useState<{ window: string; res: GetAuditWindowResponse } | null>(null);
  const [unread, setUnread] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<Refusal | null>(null);
  const [started, setStarted] = useState<{ window: string; notes: string[] } | null>(null);
  usePanelHeld(busy ? "answer" : "");

  const since = (how === "ref" ? ref : how === "date" ? date : "").trim();
  const window = how === "all" ? "all" : since && `since ${since}`;
  // a ref or a date that is still to be typed names no window
  const named = how === "last" || how === "all" || !!since;

  // each read is numbered, so what an older choice holds never stands under a newer one
  const reads = useRef(0);
  useEffect(() => {
    const mine = ++reads.current;
    setGot(null);
    setUnread("");
    if (!named || !can(caller.value, P.auditWindow)) return;
    const t = setTimeout(async () => {
      try {
        const res = await api.records.getAuditWindow({ project, window });
        if (mine === reads.current) setGot({ window, res });
      } catch (e) {
        if (mine === reads.current) setUnread(message(e));
      }
    }, REST_MS);
    return () => clearTimeout(t);
  }, [window, named]);
  useEffect(() => () => void ++reads.current, []);
  useEffect(() => void refreshSkills(project), []);

  const blocked = skillsOf()?.blocked ?? "";
  const empty = got?.res.commits === 0;

  const start = async () => {
    if (busy || !named || empty || unread || blocked) return;
    setBusy(true);
    setError(null);
    setStarted(null);
    try {
      const res = await api.runs.startSkill({ project, skill: AUDIT, args: window });
      setStarted({ window, notes: res.notes });
    } catch (e) {
      setError(refusal(e));
    } finally {
      setBusy(false);
      void refreshSkills(project);
    }
  };

  return (
    <form
      class="f-form"
      onSubmit={(e) => {
        e.preventDefault();
        void start();
      }}
    >
      {blocked && (
        <Notice tone="bad" fix="Then open this panel again.">
          No agent can be opened: {blocked}.
        </Notice>
      )}
      <OptionGroup legend="What should it cover?" options={WINDOWS} value={how} onChange={setHow} />
      {how === "ref" && <Field label="Ref" mono value={ref} placeholder="v1.2.0" onInput={setRef} />}
      {how === "date" && <DateField label="Date" value={date} hint="The audit starts at the last commit before this day." onCommit={setDate} />}
      {named && !got && !unread && can(caller.value, P.auditWindow) && <p class="f-muted">Reading what it holds</p>}
      {unread && <Notice tone="bad">{unread}</Notice>}
      {empty && <Notice>Nothing was committed in this window, so there is nothing to audit.</Notice>}
      {got && !empty && <Held got={got.res} project={project} />}
      <div class="keys">
        <Button type="submit" kind="primary" size="large" busy={busy} busyLabel="Starting" disabled={!named || empty || !!unread || !!blocked}>
          Run the audit
        </Button>
        <span class="f-muted">It asks before it starts its reviewers.</span>
      </div>
      {error && (
        <Answer>
          <Refused why={error} />
        </Answer>
      )}
      {started && (
        <Answer>
          <Notice tone="ok">
            The audit has started: {windowWords(started.window)}. What it asks comes to the <a href={href("/inbox", { p: project })}>Inbox</a>.
          </Notice>
          <Notes list={started.notes} project={project} />
        </Answer>
      )}
    </form>
  );
}
