import type { Day, DayTask } from "../../../gen/f10/v1/day_pb";
import { anchor, finished, groupClass, groupRuns, planned, radius, sizeText, taskId as id } from "../day";
import "./timeline.css";

/** How much smaller a circle is drawn once the track holds more than eight columns. */
const DENSE_SCALE = 0.6;

/** The most columns the timeline draws, which fit any width with no sideways scroll. */
export const TIMELINE_MAX = 12;

/** The row of circles: its height, where the rail runs in it, and a circle's box. */
const ROW = 88;
const RAIL = 56;
const MARK = 64;
/** The highest an arc rises above the rail. */
const RISE = 40;

/** A column of the timeline: a task, the finished ones as one mark, or the count of tasks not drawn. */
export type Col = { kind: "task"; task: DayTask; ordinal: number } | { kind: "done"; count: number } | { kind: "more"; count: number };

/**
 * timelineCols is the timeline's columns, never more than TIMELINE_MAX. The
 * finished tasks are one mark, so the open ones get the width. Then come as
 * many open ones as fit, and the count of the rest.
 */
export function timelineCols(tasks: DayTask[]): Col[] {
  const done = tasks.filter(finished).length;
  const open: Col[] = tasks.filter((t) => !finished(t)).map((task, i) => ({ kind: "task", task, ordinal: i + 1 }));
  const head: Col[] = done > 0 ? [{ kind: "done", count: done }] : [];
  const room = TIMELINE_MAX - head.length;
  if (open.length <= room) return [...head, ...open];
  return [...head, ...open.slice(0, room - 1), { kind: "more", count: open.length - (room - 1) }];
}

/** openFinished unfolds the finished tasks, since a link to a closed fold does not open it. */
function openFinished() {
  const fold = document.getElementById("day-finished");
  if (fold instanceof HTMLDetailsElement) fold.open = true;
}

/**
 * Timeline draws the Day in order, a column per open task: its circle, then
 * its place and its short name. A circle is sized by the task's change and
 * coloured by its group, named once above the first tasks in it. An arc
 * joins a task to one it waits on. The finished tasks are one filled mark
 * that opens their cards, and the next task is ringed. The columns share the
 * box's width and never scroll sideways: past TIMELINE_MAX the last column
 * says how many more there are. The groups' reasons are listed under the
 * track, outside it.
 */
export function Timeline({ day }: { day: Day }) {
  if (day.tasks.length === 0) return null;
  const groups = day.groups.map((g) => g.name);
  const cols = timelineCols(day.tasks);
  const n = cols.length;
  // the lines are drawn in columns across and pixels down, stretched over the columns
  const x = (i: number) => i + 0.5;
  const at = new Map(cols.flatMap((c, i) => (c.kind === "task" ? [[id(c.task).toUpperCase(), i] as const] : [])));
  const runs = groupRuns(cols.map((c) => (c.kind === "task" ? c.task.group : "")));
  return (
    <div class="day-timeline">
      <div class={`day-track${n > 8 ? " dense" : ""}`} style={`--n:${n}`} aria-label="The Day in order">
        {runs.map((run) => {
          const g = groups.indexOf(run.name);
          const reason = day.groups[g]?.reason;
          return (
            <div
              key={run.start}
              class={`day-band ${groupClass(g)}`}
              data-band={`${run.start}-${run.start + run.length - 1}`}
              style={`grid-column:${run.start + 1} / span ${run.length}`}
              title={reason ? `${run.name}: ${reason}` : run.name}
            >
              {/* a hand order can split a group: only its first run carries the name */}
              {runs.find((r) => r.name === run.name) === run && run.name}
            </div>
          );
        })}
        <svg class="day-lines" viewBox={`0 0 ${n} ${ROW}`} preserveAspectRatio="none" height={ROW} aria-hidden="true">
          <line class="day-rail" x1={x(0)} y1={RAIL} x2={x(n - 1)} y2={RAIL} />
          {cols.flatMap((c, i) =>
            c.kind !== "task"
              ? []
              : c.task.after.flatMap((a) => {
                  const j = at.get(a.id.toUpperCase());
                  if (j === undefined || j === i) return [];
                  const rise = Math.min(RISE, 14 + Math.abs(i - j) * 8);
                  return [
                    <path
                      key={`${i}-${j}`}
                      class="day-arc"
                      data-arc={`${j}-${i}`}
                      d={`M ${x(j)} ${RAIL} Q ${(x(i) + x(j)) / 2} ${RAIL - rise * 2} ${x(i)} ${RAIL}`}
                    />,
                  ];
                }),
          )}
        </svg>
        {cols.map((c, i) => {
          if (c.kind !== "task") {
            const done = c.kind === "done";
            return (
              <a
                key={c.kind}
                class={`day-col day-${c.kind}`}
                data-col={c.kind}
                style={`grid-column:${i + 1}`}
                href={done ? "#day-finished" : "#day-cards"}
                onClick={done ? openFinished : undefined}
              >
                <svg class="day-mark" viewBox={`0 0 ${MARK} ${ROW}`} width={MARK} height={ROW} aria-hidden="true">
                  {done && <circle class="day-dot finished gx" cx={MARK / 2} cy={RAIL} r={10} />}
                </svg>
                <span class="day-name">{done ? `${c.count} finished` : `+${c.count} more`}</span>
              </a>
            );
          }
          const t = c.task;
          // a crowded track draws its circles smaller, so neighbours do not touch
          const r = radius(t.additions + t.deletions) * (n > 8 ? DENSE_SCALE : 1);
          const title = t.task?.title ?? "";
          const size = sizeText(t.additions, t.deletions);
          const state = planned(t) ? "planned" : "closed";
          const next = id(t) === day.next;
          return (
            <a
              key={id(t)}
              class="day-col"
              data-task={id(t)}
              style={`grid-column:${i + 1}`}
              href={`#${anchor(id(t))}`}
              aria-label={title || id(t)}
              title={[title, size && `${size} lines`, state].filter(Boolean).join(" · ")}
            >
              <svg class="day-mark" viewBox={`0 0 ${MARK} ${ROW}`} width={MARK} height={ROW} aria-hidden="true">
                {next && <circle class="day-next" cx={MARK / 2} cy={RAIL} r={r + 5} />}
                <circle class={`day-dot ${state} ${groupClass(groups.indexOf(t.group))}`} data-state={state} cx={MARK / 2} cy={RAIL} r={r} />
              </svg>
              <span class="day-name">
                <span class="day-ordinal">{c.ordinal}</span>
                <span class="day-label">{t.label || title || id(t)}</span>
              </span>
              {next && <span class="day-next-word">next</span>}
            </a>
          );
        })}
      </div>
      <ul class="day-legend">
        {day.groups.map((g, i) => (
          <li key={g.name}>
            <span class={`day-swatch ${groupClass(i)}`} />
            <strong>{g.name}</strong>
            {g.reason && <span class="muted"> {g.reason}</span>}
          </li>
        ))}
        <li class="muted small">filled: finished · ring: next · size: lines changed</li>
      </ul>
    </div>
  );
}
