import type { ComponentChildren } from "preact";
import { useId, useLayoutEffect, useRef, useState } from "preact/hooks";

import { Icon } from "./Icon";
import "./list.css";
import "./picklist.css";

export interface PickRow {
  /** What the mark follows, so no two rows share one. */
  id: string;
  title: string;
  /** A second line. */
  why?: string;
  /** Something to do in place of something to pick: drawn with no id. */
  act?: boolean;
  /** It stands in the list and cannot be picked. */
  off?: boolean;
}

type ListProps = { id: string; rows: PickRow[]; mark: string; onMark: (id: string) => void; onPick: (row: PickRow) => void };

/**
 * usePick lets a text field that keeps the focus choose from a PickList: the
 * arrows move the mark and Enter hands over the marked row, undefined with
 * none. A handler that answers false leaves the key to the field. Until the
 * person moves the mark it is on the first row, or on the row first names, where
 * "" marks none. The mark follows its row when others arrive, passes to what
 * takes the place of a row that goes, and starts anew once text changes.
 */
export function usePick(o: {
  rows: PickRow[];
  text: string;
  first?: string;
  onEnter: (row?: PickRow) => void | boolean;
  /** Tab, which is left to the field without it. */
  onTab?: (row?: PickRow) => boolean;
  onPick: (row: PickRow) => void;
}) {
  const { rows, text } = o;
  const id = useId();
  const [moved, setMoved] = useState({ to: "", at: 0, text: "" });
  const held = moved.text === text ? (rows.find((r) => r.id === moved.to) ?? rows[Math.min(moved.at, rows.length - 1)]) : o.first === undefined ? rows[0] : rows.find((r) => r.id === o.first);
  const mark = held?.id ?? "";
  const onMark = (to: string) => setMoved({ to, at: rows.findIndex((r) => r.id === to), text });
  const list: ListProps = { id, rows, mark, onMark, onPick: o.onPick };
  return {
    list,
    /** What the field takes beside its own props. */
    field: {
      "aria-controls": id,
      "aria-autocomplete": "list" as const,
      "aria-activedescendant": mark ? optionId(id, mark) : undefined,
      onKeyDown: (e: KeyboardEvent) => {
        // an input method's own list has the arrows and Enter while a word is composed
        if (e.isComposing || e.metaKey || e.ctrlKey || e.altKey || e.shiftKey) return;
        const at = rows.findIndex((r) => r.id === mark);
        if (e.key === "Enter") {
          if (o.onEnter(rows[at]) === false) return;
        } else if (e.key === "Tab") {
          if (!o.onTab?.(rows[at])) return;
        } else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
          const next = e.key === "ArrowDown" ? at + 1 : at < 0 ? rows.length - 1 : at + rows.length - 1;
          if (rows.length) onMark(rows[next % rows.length].id);
        } else return;
        e.preventDefault();
      },
    },
  };
}

const optionId = (list: string, row: string) => `${list}-${encodeURIComponent(row)}`;

/** PickList is the rows a field with usePick chooses from. note is a line under them, such as what is still being asked. */
export function PickList({ label, note, ...p }: ListProps & { label: string; note?: ComponentChildren }) {
  const box = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    box.current?.querySelector("[data-highlighted]")?.scrollIntoView?.({ block: "nearest" });
  }, [p.mark]);
  return (
    <div class="f-list f-picks">
      <div ref={box} id={p.id} role="listbox" aria-label={label} class="opts">
        {p.rows.map((r) => (
          <div
            key={r.id}
            id={optionId(p.id, r.id)}
            role="option"
            class="opt"
            aria-selected={r.id === p.mark}
            aria-disabled={r.off || undefined}
            data-highlighted={r.id === p.mark ? "" : undefined}
            // the field keeps the focus
            onMouseDown={(e) => e.preventDefault()}
            // a list that moves under a pointer at rest must not take the mark
            onPointerMove={() => r.id !== p.mark && p.onMark(r.id)}
            onClick={() => !r.off && p.onPick(r)}
          >
            {r.act ? <Icon name="search" size={16} /> : <span class="id">{r.id}</span>}
            <span class="what">
              {r.title}
              {r.why && <small>{r.why}</small>}
            </span>
          </div>
        ))}
      </div>
      {/* always there, or a screen reader would not hear it change */}
      <div class="none" role="status">
        {note}
      </div>
    </div>
  );
}
