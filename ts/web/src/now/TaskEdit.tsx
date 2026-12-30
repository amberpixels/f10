import type { ComponentChildren } from "preact";
import { useEffect, useRef } from "preact/hooks";

import type { DayTask } from "../../../gen/f10/v1/day_pb";
import { addDays, taskId, zoneWords } from "../day";
import { Button } from "../kit/Button";
import { Checkbox } from "../kit/Checkbox";
import { DateField } from "../kit/DateField";
import { Field } from "../kit/Field";
import { Select } from "../kit/Select";
import { Tooltip } from "../kit/Tooltip";
import "../kit/tone.css";
import { MentionField } from "../task/MentionField";
import { cap } from "../task/progress";
import { useUnsent } from "../unsent";
import type { Off } from "./read";
import "./taskedit.css";

/** What is typed in an open edit and not saved. The page holds it, so a row that is drawn anew keeps it. */
export type Draft = {
  group?: string;
  /** The name of a new group, "" while its field is empty. */
  adding?: string;
  note?: string;
  /** The form that is open: putting it off, or sending it back to the candidates. */
  open?: "off" | "back";
  reason?: string;
  /** The date it is back and the times to land in, with a calendar. */
  to?: string;
  from?: string;
  before?: string;
  /** Why it goes back to the candidates. */
  back?: string;
};

/** The changes an edit makes. */
export type Edits = {
  up: () => void;
  down: () => void;
  group: (name: string) => void;
  note: (text: string) => void;
  /** putOff is unset where the person may not put a task off. */
  putOff?: (off: Off) => void;
  /** must is unset with no calendar. */
  must?: (on: boolean) => void;
  remove: (reason: string) => void;
};

/** The option that opens the field for a new group. A group's name is one line, so none can be this. */
const NEW_GROUP = "\n";

/** A Move is a key that swaps the task with its neighbour in the merge order, and says which that is. */
function Move(props: { label: string; result?: string; busy: boolean; onClick: () => void }) {
  const { label, result = "", busy, onClick } = props;
  return (
    <Tooltip text={result} off={!result} repeatsLabel>
      {(tip) => (
        <Button {...tip} busy={busy} disabled={!result} aria-label={result && !busy ? `${label}: ${result.replace("M", "m")}` : undefined} onClick={onClick}>
          {label}
        </Button>
      )}
    </Tooltip>
  );
}

/** Kept is a field with a word beside its name once what was typed is saved. */
function Kept({ saved, children }: { saved: boolean; children: ComponentChildren }) {
  return (
    <div class="kept">
      {children}
      <span class="f-small f-ok" role="status">
        {saved && "Saved"}
      </span>
    </div>
  );
}

/** NewGroup is the field for a group's name. Leaving it saves, and leaving it empty takes the field away. */
function NewGroup(props: { value: string; onInput: (name: string) => void; onDone: (name: string) => void }) {
  const box = useRef<HTMLDivElement>(null);
  const ready = useRef(false);
  useEffect(() => {
    // the list gives the focus back to its key as it closes, a frame or two later
    const t = setTimeout(() => {
      ready.current = true;
      box.current?.querySelector("input")?.focus();
    }, 50);
    return () => clearTimeout(t);
  }, []);
  return (
    <div ref={box} onFocusOut={() => ready.current && !props.value.trim() && props.onDone("")}>
      <Field label="Name of the new group" value={props.value} onInput={props.onInput} onCommit={props.onDone} />
    </div>
  );
}

/**
 * TaskEdit changes a task's place in Now. Choosing a group saves it, and so
 * does leaving a field. Escape closes the edit.
 */
export function TaskEdit(props: {
  task: DayTask;
  /** order is the open tasks' ids in merge order, this one's among them. */
  order: string[];
  groups: { name: string; reason: string }[];
  /** calendar is the working day, unset for a project with none. */
  calendar?: { date: string; zone: string };
  draft: Draft;
  patch: (d: Draft) => void;
  edits: Edits;
  /** Whose tasks an @ in the note finds. */
  project: string;
  /** busy names the changes that are being saved. */
  busy: (what: string) => boolean;
  /** saved is the field whose text was just saved. */
  saved?: "group" | "note";
  /** refused is why the last change was not saved. */
  refused?: ComponentChildren;
  onClose: () => void;
}) {
  const { task: t, order, groups, calendar, draft: d, patch: set, edits, busy, saved, onClose } = props;
  useUnsent(!!(d.reason || d.back || d.to || d.from || d.before || d.adding?.trim()));
  // a window that ends today makes a task due too, and no tick clears that
  const must = t.must && (t.yours.includes("must") || !t.window?.end || t.windowMissed);
  const at = order.indexOf(taskId(t));
  const group = d.group ?? t.group;
  const root = useRef<HTMLDivElement>(null);

  const save = (what: "group" | "note", typed: string) => {
    // a note is one line in a terminal, so a line break in it is a space
    const text = typed.trim().replace(/\s*\n\s*/g, " ");
    // While a save runs the task still has the text from before it, which is
    // then a change too.
    if (text === t[what] && !busy(what)) return set({ [what]: undefined });
    set({ [what]: text });
    edits[what](text);
  };

  const choose = (name: string) => (name === NEW_GROUP ? set({ adding: "" }) : (set({ adding: undefined }), save("group", name)));
  const addGroup = (typed: string) => {
    const name = typed.trim();
    // Enter takes the field away and the focus with it
    const held = !!root.current?.querySelector(".adding")?.contains(document.activeElement);
    set({ adding: undefined });
    // no name is no choice, and one that exists is that group
    if (name) save("group", groups.find((g) => g.name.toLowerCase() === name.toLowerCase())?.name ?? name);
    if (held) root.current?.querySelector<HTMLElement>(".f-select button")?.focus();
  };

  const listed = groups.some((g) => g.name === group) ? groups : [{ name: group, reason: "" }, ...groups];
  const options = [
    ...listed.map((g) => ({ value: g.name, label: g.name || "No group", hint: cap(g.reason) || undefined })),
    { value: NEW_GROUP, label: "New group..." },
  ];
  const opens = (what: "off" | "back") => ({ "aria-expanded": d.open === what, onClick: () => set({ open: d.open === what ? undefined : what }) });

  return (
    <div
      ref={root}
      class="f-edit"
      role="group"
      aria-label={`Edit ${t.task?.title || taskId(t)}`}
      onKeyDown={(e) => {
        // an open list or calendar takes its own Escape
        if (e.key !== "Escape" || e.defaultPrevented || e.currentTarget.querySelector('.f-cal[data-state="open"]')) return;
        e.preventDefault();
        onClose();
      }}
    >
      <div class="flow">
        <span class="f-muted">
          Merge order: {at + 1} of {order.length}
        </span>
        <span class="moves">
          <Move label="Move up" result={at > 0 ? `Merge before ${order[at - 1]}` : undefined} busy={busy("order")} onClick={edits.up} />
          <Move label="Move down" result={at < order.length - 1 ? `Merge after ${order[at + 1]}` : undefined} busy={busy("order")} onClick={edits.down} />
        </span>
      </div>
      <div class="group">
        <Kept saved={saved === "group"}>
          <Select label="Group" options={options} value={group} hint={cap(groups.find((g) => g.name === group)?.reason ?? "") || undefined} onChange={choose} />
        </Kept>
        {d.adding !== undefined && (
          <div class="adding">
            <NewGroup value={d.adding} onInput={(adding) => set({ adding })} onDone={addGroup} />
          </div>
        )}
      </div>
      <Kept saved={saved === "note"}>
        <MentionField
          project={props.project}
          label="Note"
          multiline
          grow
          rows={2}
          value={d.note ?? t.note}
          placeholder="a risk, an order, a blocker"
          onInput={(v) => set({ note: v })}
          onCommit={(v) => save("note", v)}
        />
      </Kept>
      {edits.must && <Checkbox label="Must be done today" checked={must} disabled={busy("must")} onChange={edits.must} />}
      <div class="flow">
        {edits.putOff && <Button {...opens("off")}>Put off</Button>}
        <Button {...opens("back")}>Back to candidates</Button>
        <span class="end">
          <Button kind="quiet" onClick={onClose}>
            Close
          </Button>
        </span>
      </div>
      {edits.putOff && d.open === "off" && (
        <form
          data-form="put-off"
          onSubmit={(e) => {
            e.preventDefault();
            // read from the form: a date typed and sent with Enter has not reached the draft yet
            const f = new FormData(e.currentTarget);
            const text = (k: string) => String(f.get(k) ?? "").trim();
            edits.putOff!(calendar ? { reason: text("reason"), to: text("to"), from: text("from"), before: text("before") } : { reason: text("reason") });
          }}
        >
          {calendar && (
            <div class="cols">
              <DateField
                label="Day"
                name="to"
                value={d.to ?? ""}
                min={addDays(calendar.date, 1)}
                zone={calendar.zone}
                hint="Empty is the next working day."
                onCommit={(to) => set({ to })}
              />
              <Field label="Not before" name="from" type="time" value={d.from ?? ""} onInput={(from) => set({ from })} />
              <Field
                label="Must land by"
                name="before"
                type="time"
                value={d.before ?? ""}
                hint={`Times are ${zoneWords(calendar.zone)}.`}
                onInput={(before) => set({ before })}
              />
            </div>
          )}
          <Field
            label="Reason, if any"
            name="reason"
            value={d.reason ?? ""}
            hint={calendar ? undefined : "It goes to the top of the candidates."}
            onInput={(v) => set({ reason: v })}
          />
          <div>
            <Button type="submit" busy={busy("put off")}>
              Put it off
            </Button>
          </div>
        </form>
      )}
      {d.open === "back" && (
        <form
          data-form="back"
          onSubmit={(e) => {
            e.preventDefault();
            edits.remove((d.back ?? "").trim());
          }}
        >
          <Field label="Why it goes back to the candidates, if you want to say" name="reason" value={d.back ?? ""} onInput={(back) => set({ back })} />
          <div>
            <Button type="submit" busy={busy("remove")}>
              Send it back
            </Button>
          </div>
        </form>
      )}
      {props.refused}
    </div>
  );
}
