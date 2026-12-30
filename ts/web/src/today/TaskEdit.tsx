import type { ComponentChildren } from "preact";
import { useId } from "preact/hooks";

import type { DayTask } from "../../../gen/f10/v1/day_pb";
import { taskId } from "../day";
import { Button } from "../kit/Button";
import { Field } from "../kit/Field";
import { Fold } from "../kit/Fold";
import { cap } from "../task/progress";
import { useUnsent } from "../unsent";
import "./taskedit.css";

/** What is typed in an open edit and not saved. The page holds it, so a row that is drawn anew keeps it. */
export type Draft = {
  group?: string;
  note?: string;
  /** Putting it off was opened. */
  off?: boolean;
  reason?: string;
  /** Sending it back to the candidates was asked for, with this reason so far. */
  back?: string;
};

/** The changes an edit makes. */
export type Edits = {
  earlier: () => void;
  later: () => void;
  group: (name: string) => void;
  note: (text: string) => void;
  /** putOff is unset where the person may not put a task off. */
  putOff?: (reason: string) => void;
  remove: (reason: string) => void;
};

/**
 * TaskEdit changes a task's place in the Day. Leaving the group or the note
 * saves it. Escape closes it.
 */
export function TaskEdit(props: {
  task: DayTask;
  /** place is the task's place among the Day's open tasks, from 1. */
  place: number;
  of: number;
  groups: { name: string; reason: string }[];
  draft: Draft;
  patch: (d: Draft) => void;
  edits: Edits;
  /** busy names the changes that are being saved. */
  busy: (what: string) => boolean;
  /** refused is why the last change was not saved. */
  refused?: ComponentChildren;
  onClose: () => void;
}) {
  const { task: t, place, of, groups, draft: d, patch: set, edits, busy, onClose } = props;
  const list = useId();
  useUnsent(!!(d.reason || d.back));
  const reason = cap(groups.find((g) => g.name === t.group)?.reason ?? "");

  const save = (what: "group" | "note", typed: string) => {
    const text = typed.trim();
    // no group is no choice, and brings the last one back. While a save runs
    // the task still has the text from before it, which is then a change too.
    if ((text === t[what] && !busy(what)) || (what === "group" && !text)) return set({ [what]: undefined });
    edits[what](text);
  };

  return (
    <div
      class="f-edit"
      role="group"
      aria-label={`Edit ${t.task?.title || taskId(t)}`}
      onKeyDown={(e) => {
        // an open calendar takes its own Escape
        if (e.key !== "Escape" || e.defaultPrevented || e.currentTarget.querySelector('.f-cal[data-state="open"]')) return;
        e.preventDefault();
        onClose();
      }}
    >
      <div class="flow">
        <span class="f-muted">
          Place {place} of {of}
        </span>
        <Button busy={busy("order")} disabled={place <= 1} onClick={edits.earlier}>
          Earlier
        </Button>
        <Button busy={busy("order")} disabled={place >= of} onClick={edits.later}>
          Later
        </Button>
      </div>
      <div class="cols">
        <Field
          label="Group"
          value={d.group ?? t.group}
          list={list}
          hint={reason || undefined}
          onInput={(v) => set({ group: v })}
          onCommit={(v) => save("group", v)}
        />
        <Field
          label="Note"
          value={d.note ?? t.note}
          placeholder="a risk, an order, a blocker"
          onInput={(v) => set({ note: v })}
          onCommit={(v) => save("note", v)}
        />
        <datalist id={list}>
          {groups.map((g) => (
            <option key={g.name} value={g.name} />
          ))}
        </datalist>
      </div>
      {edits.putOff && (
        <Fold summary="Put off" open={d.off} onToggle={(off) => off !== !!d.off && set({ off })}>
          <form
            data-form="put-off"
            onSubmit={(e) => {
              e.preventDefault();
              edits.putOff!((d.reason ?? "").trim());
            }}
          >
            <Field
              label="Reason, if any"
              name="reason"
              value={d.reason ?? ""}
              hint="It goes to the top of the candidates."
              onInput={(v) => set({ reason: v })}
            />
            <div>
              <Button type="submit" busy={busy("put off")}>
                Put it off
              </Button>
            </div>
          </form>
        </Fold>
      )}
      {d.back !== undefined && (
        <form
          data-form="back"
          onSubmit={(e) => {
            e.preventDefault();
            edits.remove((d.back ?? "").trim());
          }}
        >
          <Field label="Why it goes back to the candidates, if you want to say" name="reason" value={d.back} onInput={(back) => set({ back })} />
          <div class="flow">
            <Button type="submit" busy={busy("remove")}>
              Send it back
            </Button>
            <Button kind="quiet" onClick={() => set({ back: undefined })}>
              Cancel
            </Button>
          </div>
        </form>
      )}
      {props.refused}
      <div class="flow">
        {d.back === undefined && (
          <Button kind="quiet" onClick={() => set({ back: "" })}>
            Back to candidates
          </Button>
        )}
        <span class="end">
          <Button onClick={onClose}>Close</Button>
        </span>
      </div>
    </div>
  );
}
