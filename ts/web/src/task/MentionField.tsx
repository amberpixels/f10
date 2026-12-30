import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";

import type { TaskRef } from "../../../gen/f10/v1/tasks_pb";
import { P } from "../api";
import { type Box, Field, type FieldProps } from "../kit/Field";
import { inFence, insertText, type Mention, mentionAt } from "../kit/mention";
import { MentionList } from "../kit/MentionList";
import { type PickRow, usePick } from "../kit/PickList";
import { caller, can } from "../session";
import { forTracker, onTracker } from "./mention";
import { noteOf, rowsOf, useTaskSearch } from "./search";

/** Input that is no typing: it opens no list. */
const NOT_TYPED = /^(history|insertFromPaste|insertFromDrop)/;

type Early = { query: string; commit: () => void };

/**
 * MentionField is a Field where @ and some words find a task of the project.
 * Enter or Tab puts its id in the text. With to="tracker" it is a link, because
 * people read that text there. With no task marked, Enter does what it does in
 * any field.
 */
export function MentionField({ project, to, ...field }: Omit<FieldProps, "assist"> & { project: string; to?: "tracker" }) {
  const el = useRef<Box | null>(null);
  const [open, setOpen] = useState<Mention | null>(null);
  // where the @ stands whose list was closed with Escape, and the text then
  const shut = useRef<{ at: number; text: string } | null>(null);
  // what was selected before the last key, because a letter replaces it
  const selected = useRef([0, 0]);
  // Enter pressed before this machine answered for the text
  const early = useRef<Early | null>(null);
  const inserting = useRef(false);
  // each opening starts on the first row, whatever was marked for the same words before
  const opening = useRef(0);

  const usable = !!project && !field.disabled && can(caller.value, P.findTasks);
  const search = useTaskSearch(project, open?.query ?? "", usable && !!open, to === "tracker" ? onTracker : undefined);
  const { shown, settled } = search;
  const rows = open && shown ? rowsOf(shown) : [];
  const act = rows.find((r) => r.act);
  // For a full id the row that reads it is marked, or Enter would take a longer id in its place.
  // For words the row that asks is never marked by itself, so that Enter still sends.
  const reading = !!shown?.unread && (shown.asked === "no" || shown.asked === "asking");
  const first = shown?.unread ? (reading ? act : undefined) : rows.find((r) => !r.act);

  // when the page changes the text itself, such as after a send, the closed @ is gone
  useLayoutEffect(() => {
    if (field.value !== undefined && field.value !== shut.current?.text) shut.current = null;
  }, [field.value]);

  const close = () => {
    early.current = null;
    setOpen(null);
  };
  const put = (from: number, end: number, text: string) => {
    inserting.current = true;
    try {
      insertText(el.current!, from, end, text);
    } finally {
      inserting.current = false;
    }
  };
  const insert = (row: PickRow) => {
    const task = shown?.tasks.find((t) => t.id === row.id);
    if (!open || !task) return;
    const next = el.current!.value[open.to];
    put(open.from, open.to, textOf(task, to) + (next === undefined || next === "\n" ? " " : ""));
    close();
  };
  const pick = (row: PickRow) => (row.act ? search.ask() : insert(row));
  /** take does what Enter does to a marked row, and says whether there was anything to do. */
  const take = (row?: PickRow): boolean => {
    if (!row) return false;
    if (row.off) return shown?.asked === "asking";
    pick(row);
    return true;
  };
  const breakLine = () => {
    const at = el.current!.selectionEnd ?? el.current!.value.length;
    put(el.current!.selectionStart ?? at, at, "\n");
    close();
  };

  const chosen = usePick({
    rows,
    text: `${opening.current} ${open?.query ?? ""}`,
    first: first?.id ?? "",
    onPick: pick,
    onEnter: (row) => (settled ? take(row) : undefined),
    onTab: (row) => settled && !!row && !row.act && take(row),
  });

  // the press that came before the answer
  useEffect(() => {
    const was = early.current;
    if (!was || !settled) return;
    early.current = null;
    if (!open || was.query !== open.query || take(first)) return;
    if (field.multiline) return breakLine();
    close();
    was.commit();
    el.current?.form?.requestSubmit();
  });

  if (!usable) return <Field {...field} />;
  return (
    <Field
      {...field}
      assist={{
        attrs: open ? { ...chosen.field, onKeyDown: undefined } : { "aria-autocomplete": "list" },
        onKeyDown: (e, commit) => {
          const box = e.currentTarget as Box;
          selected.current = [box.selectionStart ?? 0, box.selectionEnd ?? 0];
          if (!open) return;
          if (early.current && field.multiline && !/^(Shift|Control|Alt|Meta|Escape)$/.test(e.key)) {
            // typed on after Enter: the line breaks first, and this key comes after it
            breakLine();
            return;
          }
          chosen.field.onKeyDown(e);
          if (e.key !== "Enter" || !e.defaultPrevented || settled) return;
          early.current = { query: open.query, commit };
          search.hurry();
        },
        onText: (box, e) => {
          el.current = box;
          early.current = null;
          if (inserting.current) return;
          const at = box.selectionEnd ?? box.value.length;
          const s = shut.current;
          const [from, end] = selected.current;
          selected.current = [0, 0];
          if (s && from <= s.at && s.at < end) shut.current = null;
          else if (s) {
            const more = box.value.length - s.text.length;
            // what is typed before that @ moves it
            const moved = at - Math.max(more, 0) <= s.at ? s.at + more : s.at;
            shut.current = box.value[moved] === "@" ? { at: moved, text: box.value } : null;
          }
          const m = NOT_TYPED.test(e.inputType ?? "") ? null : mentionAt(box.value, at);
          const next = m && m.from !== shut.current?.at && !(to === "tracker" && inFence(box.value, m.from)) ? m : null;
          if (next && !open) opening.current++;
          setOpen(next);
        },
        onCursor: (box) => {
          if (open && (box.selectionStart !== open.to || box.selectionEnd !== open.to)) close();
        },
        onLeave: close,
        list: open && (
          <MentionList
            {...chosen.list}
            label="Tasks"
            note={shown && noteOf(shown)}
            hidden={!shown}
            field={() => el.current}
            at={open.from}
            onClose={(escape) => {
              if (escape) shut.current = { at: open.from, text: el.current?.value ?? "" };
              close();
            }}
          />
        ),
      }}
    />
  );
}

const textOf = (t: TaskRef, to?: "tracker") => (to === "tracker" ? forTracker(t) : t.id);
