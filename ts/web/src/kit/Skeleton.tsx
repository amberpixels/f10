import { Icon } from "./Icon";
import "./skeleton.css";
import "./tone.css";

/** The columns at the end of a row, as wide as the real list's. */
const ENDS = { tasks: [124, 250, 136], rows: [92] };

/**
 * Skeleton holds the place of what is still being read, in its measures, so
 * the page does not move when it comes. A screen reader hears label instead.
 */
export function Skeleton(props: {
  /** tasks have an id before the title, rows have none, text is lines of a document, panel is one Panel, line is the line under a page's title. */
  of: "tasks" | "rows" | "text" | "panel" | "line";
  /** How many rows, or lines of text. */
  rows?: number;
  /** The list comes in groups, so a head stands over it. */
  head?: boolean;
  /** The widths of the columns after the title, in px, where the list has its own. */
  ends?: number[];
  label?: string;
  /** Another skeleton beside this one says the label. */
  quiet?: boolean;
}) {
  const { of, rows = 8, head, label = "Loading", quiet } = props;
  return (
    <div class="f-skel" data-of={of} role={quiet ? undefined : "status"}>
      {!quiet && <span class="f-sr">{label}</span>}
      <div class="shape" aria-hidden="true">
        {of === "text" && times(rows, (i) => <i key={i} class="bar line" />)}
        {of === "line" && <i class="bar lead" />}
        {of === "panel" && (
          <div class="box">
            <i class="bar title" />
            <i class="bar line" />
            <i class="bar line" />
            <i class="bar key" />
          </div>
        )}
        {(of === "tasks" || of === "rows") && (
          <>
            {head && <div class="head" />}
            <div>
              {times(rows, (i) => (
                <div key={i} class="row">
                  {of === "tasks" && <i class="bar id" />}
                  <span class="what">
                    <i class="bar title" />
                    <i class="bar second" />
                  </span>
                  {(props.ends ?? ENDS[of]).map((width, n) => (
                    <span key={n} class="end" style={{ width: `${width}px` }}>
                      <i class="bar" />
                    </span>
                  ))}
                </div>
              ))}
            </div>
          </>
        )}
      </div>
      {!quiet && of !== "line" && (
        <div class="slow" aria-hidden="true">
          <Icon name="run" class="f-spin" />
          {label}
        </div>
      )}
    </div>
  );
}

const times = <T,>(n: number, draw: (i: number) => T) => Array.from({ length: n }, (_, i) => draw(i));
