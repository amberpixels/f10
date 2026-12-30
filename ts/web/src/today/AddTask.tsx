import type { Day } from "../../../gen/f10/v1/day_pb";
import type { TaskRef } from "../../../gen/f10/v1/tasks_pb";
import { useAction } from "../action";
import { Notice } from "../kit/Notice";
import { SearchField, type Suggestion } from "../kit/SearchField";
import { useState } from "preact/hooks";
import { cap, stepText } from "../task/progress";
import "./addtask.css";

/** What a tracker takes for a task: its id, a number or its address. */
const AN_ID = /^(#?\d+|[A-Za-z][A-Za-z0-9]*-T?\d+|https?:\/\/\S+)$/;

/**
 * offered is what the field suggests: the Day's candidates, then the tasks
 * the ledger found. Text that is an id stands first, as the task it names or
 * as it is, since the tracker may know a task this machine has never seen.
 * Enter takes the first, and FT-99 must never add FT-990.
 */
export function offered(day: Day, found: TaskRef[], typed: string): Suggestion[] {
  const out = new Map<string, Suggestion>();
  const add = (s: Suggestion) => s.id && !out.has(s.id.toUpperCase()) && out.set(s.id.toUpperCase(), s);
  for (const c of day.candidates) {
    const why = c.putOff ? `You put it off${c.reason && `: ${c.reason}`}` : c.removed ? `You sent it back${c.reason && `: ${c.reason}`}` : [cap(c.why?.text ?? ""), c.progress && stepText(c.progress)].filter(Boolean).join(", ");
    add({ id: c.task?.id ?? "", title: c.task?.title ?? "", why });
  }
  for (const t of found) add({ id: t.id, title: t.title });
  const text = typed.trim();
  const named = out.get(text.toUpperCase()) ?? (AN_ID.test(text) ? { id: text, title: "Add it by its id" } : undefined);
  return named ? [named, ...[...out.values()].filter((s) => s !== named)] : [...out.values()];
}

/** AddTask puts a task in the Day, found by its id or by words of its title. */
export function AddTask(props: { day: Day; found: TaskRef[]; onFind: (query: string) => void; add: (task: string) => Promise<unknown> }) {
  const { day, found, onFind, add } = props;
  const [typed, setTyped] = useState("");
  const a = useAction();
  return (
    <div class="f-day-add">
      <SearchField
        label="Add a task by id or title"
        suggestions={offered(day, found, typed)}
        onInput={(text) => {
          setTyped(text);
          onFind(text);
        }}
        onPick={(s) =>
          void a.run(async () => {
            await add(s.id);
            return "";
          })
        }
      />
      {a.busy && <span class="f-muted" role="status">Adding it…</span>}
      {a.error && (
        <Notice tone="bad" fix={a.error.fix && `Fix: ${a.error.fix}`}>
          {a.error.reason}
        </Notice>
      )}
    </div>
  );
}
