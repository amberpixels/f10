import { useEffect, useRef, useState } from "preact/hooks";

import { StartMode } from "../../../gen/f10/v1/runs_pb";
import { addToNow } from "../now/read";
import type { TaskRef } from "../../../gen/f10/v1/tasks_pb";
import { P, refusal, type Refusal } from "../api";
import { Button } from "../kit/Button";
import { Checkbox } from "../kit/Checkbox";
import { Facts } from "../kit/Facts";
import { Field } from "../kit/Field";
import { Notice } from "../kit/Notice";
import { caller, can } from "../session";
import { api, dayChanged, refreshRuns, rememberTitles } from "../store";
import { TaskLink, TrackerLink } from "../task/links";
import { MentionField } from "../task/MentionField";
import { Answer, Notes, Refused, type StartAnswer, StartSaid } from "./Answer";
import { usePanelHeld } from "./panels";
import { notesOf } from "./start";

type Step = "create" | "add" | "start";

/** What became of the last task: each step after the create went through, was refused, or was not asked for. */
type Made = { task: TaskRef; notes: string[]; added?: true | Refusal; started?: StartAnswer | Refusal };

/**
 * NewTask makes a task, and on demand puts it in Now and starts it. The
 * task is made once: a later step that is refused is tried again alone.
 */
export function NewTask({ project }: { project: string }) {
  const [title, setTitle] = useState("");
  const [body, setBody] = useState("");
  const [toNow, setToNow] = useState(false);
  const [missing, setMissing] = useState(false);
  const [busy, setBusy] = useState<{ step: Step; start: boolean } | null>(null);
  const [error, setError] = useState<Refusal | null>(null);
  const [made, setMade] = useState<Made | null>(null);
  const working = useRef(false);
  const form = useRef<HTMLFormElement>(null);
  const c = caller.value;
  usePanelHeld(busy ? "answer" : title.trim() || body.trim() ? "text" : "");

  const [assignee, setAssignee] = useState("");
  const asks = can(c, P.newTaskDefaults);
  useEffect(() => {
    let gone = false;
    setAssignee("");
    if (!asks) return;
    api.tasks.getNewTaskDefaults({ project }).then(
      (d) => !gone && setAssignee(d.problem ? `nobody: ${d.problem}` : d.assignee),
      // the create says itself when it cannot assign the task
      () => {},
    );
    return () => {
      gone = true;
    };
  }, [project, asks]);

  const add = async (task: TaskRef) => {
    setBusy((b) => ({ step: "add", start: !!b?.start }));
    let added: Made["added"] = true;
    try {
      await addToNow(project, task.id);
      // for a token that may not follow events
      dayChanged.value++;
    } catch (e) {
      added = refusal(e);
    }
    setMade((m) => m && { ...m, added });
  };

  const start = async (task: TaskRef) => {
    setBusy({ step: "start", start: true });
    let started: Made["started"];
    try {
      const reply = await api.runs.start({ project, token: task.id, mode: StartMode.SHIP });
      started = { reply, typed: task.id };
      void refreshRuns();
    } catch (e) {
      started = refusal(e);
    }
    setMade((m) => m && { ...m, started });
  };

  /** alone runs one thing at a time: a second click while a call runs does nothing. */
  const alone = async (f: () => Promise<void>) => {
    if (working.current) return;
    working.current = true;
    try {
      await f();
    } finally {
      working.current = false;
      setBusy(null);
    }
  };

  const create = (andStart: boolean) => {
    if (!title.trim()) {
      setMissing(true);
      form.current?.querySelector("input")?.focus();
      return;
    }
    void alone(async () => {
      setBusy({ step: "create", start: andStart });
      setError(null);
      setMade(null);
      let task: TaskRef | undefined;
      try {
        const res = await api.tasks.createTask({ project, title, body });
        task = res.task;
        if (task) {
          rememberTitles(project, [task]);
          setMade({ task, notes: notesOf(res.printed) });
        } else {
          setError({ reason: "The task was made, but the daemon did not name it.", fix: "Look for it in the tracker." });
        }
      } catch (e) {
        setError(refusal(e));
        return;
      }
      // what was typed while the call ran is the next task's
      setTitle((t) => (t === title ? "" : t));
      setBody((b) => (b === body ? "" : b));
      setToNow(false);
      if (!task) return;
      if (toNow) await add(task);
      if (andStart) await start(task);
    });
  };

  const { task, added, started } = made ?? {};
  return (
    <form
      ref={form}
      class="f-form"
      onSubmit={(e) => {
        e.preventDefault();
        create(false);
      }}
    >
      <Field
        label="Title"
        value={title}
        error={missing ? "Give the task a title." : undefined}
        onInput={(v) => {
          setTitle(v);
          setMissing(false);
        }}
      />
      <MentionField
        project={project}
        to="tracker"
        label="What and why"
        multiline
        rows={9}
        value={body}
        onInput={setBody}
        hint="Markdown works, and @ finds a task. Plain words are fine: an agent plans from them."
      />
      {can(c, P.editNow) && <Checkbox label="Add it to Now" checked={toNow} onChange={setToNow} />}
      <Facts rows={[["Assignee", assignee]]} />
      <div class="keys">
        <Button type="submit" kind="primary" size="large" busy={!!busy && !busy.start} busyLabel="Creating" disabled={!!busy?.start}>
          Create task
        </Button>
        {can(c, P.start) && (
          <Button
            kind="quiet"
            size="large"
            busy={!!busy?.start}
            busyLabel={busy?.step === "start" ? "Starting" : "Creating"}
            disabled={!!busy && !busy.start}
            onClick={() => create(true)}
          >
            Create and start
          </Button>
        )}
      </div>
      {error && (
        <Answer>
          <Refused why={error} />
        </Answer>
      )}
      {made && task && (
        <Answer key={task.id}>
          <Notice tone="ok" action={<TrackerLink task={task} />}>
            Created <TaskLink task={task} project={project} inline opens="page" />
          </Notice>
          <Notes list={made.notes} project={project} />
          {added === true && <Notice tone="ok">It is in Now.</Notice>}
          {added && added !== true && <Refused what="Not added to Now." why={added} busy={busy?.step === "add"} again={() => void alone(() => add(task))} />}
          {started && "reply" in started && <StartSaid answer={started} project={project} />}
          {started && "reason" in started && <Refused what="Not started." why={started} busy={busy?.step === "start"} again={() => void alone(() => start(task))} />}
        </Answer>
      )}
    </form>
  );
}
