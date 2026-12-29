import { useState } from "preact/hooks";

import { StartMode } from "../../../gen/f10/v1/runs_pb";
import { message, P } from "../api";
import { caller, can } from "../session";
import { api, refreshRuns } from "../store";
import { useUnsent } from "../unsent";
import { Section, TaskLink } from "./common";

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
  return { busy, error, done, run, clear: () => setDone("") };
}

const field = (set: (v: string) => void) => (e: Event) => set((e.target as HTMLInputElement).value);

/**
 * taskList reads the entries as f10 start takes them, separated by spaces.
 * A comma or an @ inside one is its order, which the daemon parses, so each
 * word goes through whole. `--` between two ids makes a range.
 */
export function taskList(raw: string): { ids: string[]; range: boolean } {
  const range = /(^|\s)--(\s|$)/.test(raw);
  const ids = raw.split(/\s+/).filter((s) => s && s !== "--");
  return { ids, range };
}

/** startReply is what a start says it did with a batch, in the ids as the
 * user typed them. It is "" for one task started alone, which Started draws by name. */
export function startReply(r: { batch: number; attached: boolean; task: string; branch: string }, typed: string) {
  if (r.attached) return `Joined batch ${r.batch}`;
  return r.batch ? `Batch ${r.batch} runs ${typed}` : "";
}

/** Started names one task a start opened, and the branch it is on. */
export function Started(props: { task: string; branch: string; project: string }) {
  return (
    <p class="ok">
      Started <TaskLink task={{ id: props.task }} project={props.project} /> on {props.branch}
    </p>
  );
}

// StartForm is f10 start's: one id or several, an order with , and @, a range with --, and how far
// the agents run. A flow start runs as a batch, which opens its tasks after
// the call. A discussion opens one agent.
function StartForm({ project }: { project: string }) {
  const [tasks, setTasks] = useState("");
  const [mode, setMode] = useState(StartMode.SHIP);
  const [flow, setFlow] = useState("");
  const [pace, setPace] = useState("");
  const [parallel, setParallel] = useState("");
  const [started, setStarted] = useState<{ task: string; branch: string; project: string } | null>(null);
  const f = useForm();
  // the ids stay in the field after a start, and are not unsent then
  useUnsent(!!tasks.trim() && !f.done && !started);

  return (
    <form
      class="card form"
      onSubmit={(e) => {
        e.preventDefault();
        setStarted(null);
        void f.run(async () => {
          const { ids, range } = taskList(tasks);
          const r = await api.runs.start({
            project,
            token: ids[0] ?? "",
            tasks: ids.slice(1),
            range,
            mode,
            flow,
            pace,
            parallel: Number(parallel) || 0,
          });
          if (!r.batch && !r.attached) setStarted({ task: r.task, branch: r.branch, project });
          return startReply(r, ids.join(range ? " -- " : " "));
        });
      }}
    >
      <h3>Start tasks</h3>
      <label>
        Task ids
        <input
          value={tasks}
          onInput={(e) => {
            f.clear();
            setStarted(null);
            setTasks((e.target as HTMLInputElement).value);
          }}
           placeholder="FT-1 FT-2, FT-1,FT-2 to stack, or FT-1 -- FT-2 for a range" required />
      </label>
      <label>
        Mode
        <select value={mode} onChange={(e) => setMode(Number((e.target as HTMLSelectElement).value))}>
          <option value={StartMode.SHIP}>ship</option>
          <option value={StartMode.PLAN}>plan</option>
          <option value={StartMode.DISCUSS}>discuss</option>
        </select>
      </label>
      <div class="row">
        <label>
          Flow
          <input value={flow} onInput={field(setFlow)} placeholder="project default" />
        </label>
        <label>
          Pace
          <input value={pace} onInput={field(setPace)} placeholder="default" />
        </label>
        <label>
          Parallel
          <input value={parallel} inputMode="numeric" onInput={field(setParallel)} />
        </label>
      </div>
      {f.error && <p class="error">{f.error}</p>}
      {f.done && <p class="ok">{f.done}</p>}
      {started && <Started {...started} />}
      <button type="submit" disabled={f.busy}>
        {f.busy ? "Starting…" : "Start"}
      </button>
    </form>
  );
}

export function Start({ project }: { project: string }) {
  const c = caller.value;
  return <Section title="Start">{can(c, P.start) && <StartForm project={project} />}</Section>;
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
