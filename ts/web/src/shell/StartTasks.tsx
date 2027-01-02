import { useEffect, useRef, useState } from "preact/hooks";

import type { Settings } from "../../../gen/f10/v1/projects_pb";
import { StartMode } from "../../../gen/f10/v1/runs_pb";
import { P, refusal, type Refusal } from "../api";
import { Button } from "../kit/Button";
import { Field } from "../kit/Field";
import { Fold } from "../kit/Fold";
import { OptionGroup } from "../kit/OptionGroup";
import { Select } from "../kit/Select";
import { caller, can } from "../session";
import { pickFlow, pickPace } from "../settings/model";
import { api, refreshRuns } from "../store";
import { Answer, Refused, type StartAnswer, StartSaid } from "./Answer";
import { selected, startWith, usePanelHeld } from "./panels";
import { taskList } from "./start";

const MODES = [
  { value: "ship", label: "Ship", hint: "Plan, build and run the project's flow to its end", mode: StartMode.SHIP },
  { value: "plan", label: "Plan", hint: "Write the plan and stop before any code", mode: StartMode.PLAN },
  { value: "discuss", label: "Discuss", hint: "Read the task, sum it up and wait for you", mode: StartMode.DISCUSS },
];

/**
 * StartTasks opens agents on tasks. The ids go through as typed, because the
 * daemon parses their order, a range, a profile or a request's address.
 */
export function StartTasks({ project }: { project: string }) {
  const [tasks, setTasks] = useState(() => selected.peek().join(" "));
  const [how, setHow] = useState("ship");
  const [flow, setFlow] = useState(() => startWith.peek().flow);
  const [pace, setPace] = useState(() => startWith.peek().pace);
  // null until they are read, and where they cannot be: a name is then typed
  const [settings, setSettings] = useState<Settings | null>(null);
  const reads = can(caller.value, P.settings);
  const [atOnce, setAtOnce] = useState("");
  // what an address chose is shown
  const [unfolded] = useState(!!(flow || pace));
  const typed = [tasks, flow, pace, atOnce].map((t) => t.trim()).join("\n");
  // what was filled in or sent last, which is not unsent
  const [settled, setSettled] = useState(typed);
  const [missing, setMissing] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<Refusal | null>(null);
  const [answer, setAnswer] = useState<StartAnswer | null>(null);
  const working = useRef(false);
  const form = useRef<HTMLFormElement>(null);
  usePanelHeld(busy ? "answer" : typed.trim() && typed !== settled ? "text" : "");

  // the daemon refuses a flow with a mode that stops before it, and a cap on one agent
  const noFlow = how !== "ship";
  const noCap = how === "discuss";

  useEffect(() => {
    if (!reads) return;
    let gone = false;
    api.projects
      .getSettings({ project })
      .then((res) => !gone && setSettings(res.settings ?? null))
      .catch(() => {});
    return () => {
      gone = true;
    };
  }, [project, reads]);

  const start = async () => {
    if (working.current) return;
    const { ids, range } = taskList(tasks);
    if (ids.length === 0) {
      setMissing(true);
      form.current?.querySelector("input")?.focus();
      return;
    }
    working.current = true;
    setBusy(true);
    setError(null);
    setAnswer(null);
    try {
      const reply = await api.runs.start({
        project,
        token: ids[0],
        tasks: ids.slice(1),
        range,
        mode: MODES.find((m) => m.value === how)?.mode,
        flow: noFlow ? "" : flow.trim(),
        pace: pace.trim(),
        parallel: noCap ? 0 : Number(atOnce) || 0,
      });
      setAnswer({ reply, typed: ids.join(range ? " -- " : " ") });
      setSettled(typed);
      void refreshRuns();
    } catch (e) {
      setError(refusal(e));
    } finally {
      working.current = false;
      setBusy(false);
    }
  };

  return (
    <form
      ref={form}
      class="f-form"
      onSubmit={(e) => {
        e.preventDefault();
        void start();
      }}
    >
      <Field
        label="Tasks"
        mono
        value={tasks}
        placeholder="FT-1 FT-2"
        hint="A space runs them side by side. A comma stacks the second on the first. Two hyphens make a range."
        error={missing ? "Name at least one task." : undefined}
        onInput={(v) => {
          setTasks(v);
          setMissing(false);
          setAnswer(null);
        }}
      />
      <OptionGroup legend="How far should the agents go?" options={MODES} value={how} onChange={setHow} />
      <Fold summary="Flow, pace and how many at once" open={unfolded}>
        <div class="cols">
          {settings ? (
            <>
              <Select label="Flow" value={flow} options={pickFlow(settings, flow)} onChange={setFlow} disabled={noFlow} hint={noFlow ? "Only Ship runs a flow." : undefined} />
              <Select label="Pace" value={pace} options={pickPace(settings, pace)} onChange={setPace} />
            </>
          ) : (
            <>
              <Field label="Flow" value={flow} onInput={setFlow} placeholder="Project default" disabled={noFlow} hint={noFlow ? "Only Ship runs a flow." : undefined} />
              <Field label="Pace" value={pace} onInput={setPace} placeholder="Default" />
            </>
          )}
          <Field label="At once" type="number" min="1" value={atOnce} onInput={setAtOnce} disabled={noCap} hint={noCap ? "Discuss opens one agent." : undefined} />
        </div>
      </Fold>
      <div class="keys">
        <Button type="submit" kind="primary" size="large" busy={busy} busyLabel="Starting">
          Start
        </Button>
      </div>
      {error && (
        <Answer>
          <Refused why={error} />
        </Answer>
      )}
      {answer && (
        <Answer>
          <StartSaid answer={answer} project={project} />
        </Answer>
      )}
    </form>
  );
}
