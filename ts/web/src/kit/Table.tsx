import type { ComponentChildren } from "preact";
import { useId } from "preact/hooks";

import "./table.css";
import "./tone.css";

export interface Column {
  key: string;
  label: string;
  /** Numbers, lined up at the right. */
  num?: boolean;
}

/** Table compares facts by column. label is its name for a screen reader. Tasks go in a TaskList. */
export function Table(props: { label: string; columns: Column[]; rows: Record<string, ComponentChildren>[] }) {
  const id = useId();
  const cls = (c: Column) => (c.num ? "num" : undefined);
  return (
    // the box takes the focus, or a keyboard could not scroll a wide table
    <div class="f-scroll" role="region" aria-labelledby={id} tabIndex={0}>
      <table class="f-table">
        <caption id={id} class="f-sr">
          {props.label}
        </caption>
        <thead>
          <tr>
            {props.columns.map((c) => (
              <th key={c.key} scope="col" class={cls(c)}>
                {c.label}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {props.rows.map((r, i) => (
            <tr key={i}>
              {props.columns.map((c) => (
                <td key={c.key} class={cls(c)}>
                  {r[c.key]}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
