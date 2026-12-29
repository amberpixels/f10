import type { ComponentChildren } from "preact";
import { useId } from "preact/hooks";

import type { DayTask } from "../../../gen/f10/v1/day_pb";
import { dayAfter, taskId, zoneWords } from "../day";
import { Button } from "../kit/Button";
import { Checkbox } from "../kit/Checkbox";
import { DateField } from "../kit/DateField";
import { Field } from "../kit/Field";
import { Fold } from "../kit/Fold";
import { cap } from "../task/progress";
import { useUnsent } from "../unsent";
import "./taskedit.css";

/** What is typed in an open edit and not saved. The page holds it, so a row that is drawn anew keeps it. */
export type Draft = {
  group?: string;
  note?: string;
  moving?: boolean;
  to?: string;
  from?: string;
  before?: string;
  reason?: string;
  /** Sending it back to the candidates was asked for, with this reason so far. */
  back?: string;
};

/** The changes an edit makes. */
export type Edits = {
  earlier: () => void;
  later: () => void;
  must: (on: boolean) => void;
  group: (name: string) => void;
  note: (text: string) => void;
  /** move is unset where the person may not put a task off. */
  move?: (reason: string, from: string, before: string, to: string) => void;
  remove: (reason: string) => void;
};

/**
 * TaskEdit is a task's place in the Day: its order, whether it must be done
 * on the date, its group and note, and putting it off. Leaving the group or
 * the note saves it. Escape closes it.
 */
export function TaskEdit(props: {
  task: DayTask;
  /** must is the person's own word, apart from a window that ends on the date. */
  must: boolean;
  /** place is the task's place among the Day's open tasks, from 1. */
  place: number;
  of: number;
  date: string;
  zone: string;
  /** today is "today", or "this day" on a page of another date. */
  today: string;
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
  const { task: t, place, of, date, zone, today, groups, draft: d, patch: set, edits, busy, onClose } = props;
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
        <Checkbox label={`Must be done ${today}`} checked={props.must} disabled={busy("must")} onChange={edits.must} />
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
      {edits.move && (
        <Fold summary="Move to another day" open={d.moving} onToggle={(moving) => moving !== !!d.moving && set({ moving })}>
          <form
            data-form="move"
            onSubmit={(e) => {
              e.preventDefault();
              // read from the form: a date typed and sent with Enter has not reached the draft yet
              const f = new FormData(e.currentTarget);
              const text = (k: string) => String(f.get(k) ?? "").trim();
              edits.move!(text("reason"), text("from"), text("before"), text("to"));
            }}
          >
            <div class="cols">
              <DateField
                label="Day"
                name="to"
                value={d.to ?? ""}
                min={dayAfter(date)}
                zone={zone}
                hint="Empty is the next working day."
                onCommit={(to) => set({ to })}
              />
              <Field label="Not before" name="from" type="time" value={d.from ?? ""} onInput={(from) => set({ from })} />
              <Field
                label="Must land by"
                name="before"
                type="time"
                value={d.before ?? ""}
                hint={zone && `Times are ${zoneWords(zone)}.`}
                onInput={(before) => set({ before })}
              />
            </div>
            <Field label="Reason, if any" name="reason" value={d.reason ?? ""} onInput={(v) => set({ reason: v })} />
            <div>
              <Button type="submit" busy={busy("move")}>
                Move it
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
