import type { ComponentChildren } from "preact";

import "./facts.css";

/** Facts is names and values. A row with no value is left out. */
export function Facts({ rows }: { rows: [name: string, value: ComponentChildren][] }) {
  const known = rows.filter(([, v]) => v !== undefined && v !== null && v !== false && v !== "");
  if (known.length === 0) return null;
  return (
    <dl class="f-facts">
      {known.map(([name, value]) => (
        <div key={name}>
          <dt>{name}</dt>
          <dd>{value}</dd>
        </div>
      ))}
    </dl>
  );
}
