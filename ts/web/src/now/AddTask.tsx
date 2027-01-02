import type { Ref } from "preact";
import { useState } from "preact/hooks";

import type { TaskRef } from "../../../gen/f10/v1/tasks_pb";
import { useAction } from "../action";
import { Button } from "../kit/Button";
import { Icon } from "../kit/Icon";
import { Notice } from "../kit/Notice";
import { Popover } from "../kit/Popover";
import { SearchField, type Suggestion } from "../kit/SearchField";
import { ago } from "../format";
import { cap, stepText } from "../task/progress";
import type { Listing } from "./read";
import "./addtask.css";

/** What a tracker takes for a task: its id, a number or its address. */
const AN_ID = /^(#?\d+|[A-Za-z][A-Za-z0-9]*-T?\d+|https?:\/\/\S+)$/;

/**
 * offered is what the field suggests: the candidates, then the tasks
 * the ledger found. Text that is an id stands first, as the task it names or
 * as it is, since the tracker may know a task this machine has never seen.
 * Enter takes the first, and FT-99 must never add FT-990.
 */
export function offered(listing: Pick<Listing, "candidates">, found: TaskRef[], typed: string): Suggestion[] {
  const out = new Map<string, Suggestion>();
  const add = (s: Suggestion) => s.id && !out.has(s.id.toUpperCase()) && out.set(s.id.toUpperCase(), s);
  for (const c of listing.candidates) {
    const why = c.putOff ? `You put it off${c.putOffAt ? ` ${ago(c.putOffAt)}` : ""}${c.reason && `: ${c.reason}`}` : c.removed ? `You sent it back${c.reason && `: ${c.reason}`}` : [cap(c.why?.text ?? ""), c.progress && stepText(c.progress)].filter(Boolean).join(", ");
    add({ id: c.task?.id ?? "", title: c.task?.title ?? "", why });
  }
  for (const t of found) add({ id: t.id, title: t.title });
  const text = typed.trim();
  const named = out.get(text.toUpperCase()) ?? (AN_ID.test(text) ? { id: text, title: "Add it by its id" } : undefined);
  return named ? [named, ...[...out.values()].filter((s) => s !== named)] : [...out.values()];
}

/** AddTask puts a task in Now, found by its id or by words of its title. */
export function AddTask(props: { listing: Listing; found: TaskRef[]; onFind: (query: string) => void; add: (task: string) => Promise<unknown>; onAdded?: () => void }) {
  const { listing, found, onFind, add, onAdded } = props;
  const [typed, setTyped] = useState("");
  const a = useAction();
  return (
    <div class="f-now-add">
      <SearchField
        label="Add a task by id or title"
        suggestions={offered(listing, found, typed)}
        onInput={(text) => {
          setTyped(text);
          onFind(text);
        }}
        onPick={(s) =>
          void a
            .run(async () => {
              await add(s.id);
              return "";
            })
            .then((taken) => taken && onAdded?.())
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

/** AddToNow is the key that opens AddTask's field. It closes once a task is added. open is held by the page, whose search opens it too. */
export function AddToNow(props: Omit<Parameters<typeof AddTask>[0], "onAdded"> & { open: boolean; onOpenChange: (open: boolean) => void; keyRef?: Ref<HTMLDivElement> }) {
  const { open, onOpenChange, keyRef, ...field } = props;
  return (
    <div ref={keyRef} class="f-now-adds">
      <Popover
        label="Add to Now"
        class="f-addpop"
        open={open}
        onOpenChange={onOpenChange}
        trigger={(key) => (
          <Button {...key}>
            <Icon name="plus" size={14} />
            Add to Now
          </Button>
        )}
      >
        <AddTask {...field} onAdded={() => onOpenChange(false)} />
      </Popover>
    </div>
  );
}
