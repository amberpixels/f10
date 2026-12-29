import type { ComponentChildren } from "preact";
import { useEffect, useRef, useState } from "preact/hooks";

import { DayTaskState, type Day, type DayCandidate, type DayTask } from "../../../gen/f10/v1/day_pb";
import type { TaskRef } from "../../../gen/f10/v1/tasks_pb";
import { useAction } from "../action";
import { message, P } from "../api";
import { blocksOf, dashboardOf, fileReader, templateOf } from "../custom/dashboard";
import type { DayCall, DayChange } from "../custom/dayActions";
import { DayTemplate, type Link } from "../custom/host";
import { groupClass, groupRuns, moved, radius, sizeText, windowText, windowWarning } from "../day";
import { ago } from "../format";
import { href } from "../router";
import { caller, can } from "../session";
import { api, bound, boardChanged, dayChanged, failing, project as current, projects, rememberTitles, setProject, sourceOf } from "../store";
import { NextLine } from "./Board";
import { PrLink, ProjectPicker, Section, SourceNotice, StaleTag, TaskLink, TaskList, useFollow } from "./common";
import { Refused } from "./Actions";
import { PickLine } from "./Pick";
import { ServerChips } from "./Servers";
import { Bundle, type BundleActions } from "../task/Bundle";
import { TaskProgress } from "../task/TaskProgress";
import { bundleActions } from "./bundle";

type Change = DayChange;

/** The Day's blocks as built in, and every block it can draw. */
export const DAY_BLOCKS = ["timeline", "cards", "moved", "candidates"];
/** left_out is the candidates' old name, which a project's layout may still use. */
export const DAY_KNOWN = ["timeline", "cards", "moved", "candidates", "left_out"];

/** How much smaller a circle is drawn once the track holds more than eight columns. */
const DENSE_SCALE = 0.6;

/** The most columns the timeline draws, which fit any width with no sideways scroll. */
export const TIMELINE_MAX = 12;

/** The shortest text the ledger is asked for a task to add, and how long typing must pause first. */
const FIND_MIN = 2;
const FIND_PAUSE_MS = 300;

/** What a person can do to a Day. Each is one call. */
export type DayActions = {
  order: (ids: string[]) => void;
  group: (task: string, name: string) => void;
  note: (task: string, text: string) => void;
  remove: (task: string, reason: string) => void;
  add: (task: string) => void;
  /** move puts the task off to the date to, the next working day when it is empty. */
  move: (task: string, reason: string, from: string, before: string, to?: string) => void;
  /** must sets or clears the person's word that the task is for this date. */
  must: (task: string, on: boolean) => void;
  /** resetOrder gives a hand order back to the facts. */
  resetOrder: () => void;
  /** settle sends the task's agent the command that settles what holds it. It is unset where the caller may not. */
  settle?: (task: string, command: string) => Promise<string>;
  /** bundle is what the person can do to the bundle a task leads and to its sign-offs, undefined where the caller may not. */
  bundle?: (lead: string) => BundleActions | undefined;
};

const finished = (t: DayTask) => t.state === DayTaskState.FINISHED;
const planned = (t: DayTask) => t.state === DayTaskState.PLANNED || t.state === DayTaskState.UNSPECIFIED;
const id = (t: DayTask) => t.task?.id ?? "";
const anchor = (task: string) => `day-task-${task}`;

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

/** openFinished unfolds the finished cards, since a link to a closed fold does not open it. */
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

function Window({ task, now }: { task: DayTask; now: number }) {
  const text = windowText(task.window);
  if (!text) return null;
  const warn = planned(task) ? windowWarning(task.window, now) : "";
  return (
    <p class="small">
      Window: {text}
      {warn && (
        <strong class="day-warn" role="status">
          {" "}
          ⚠ {warn}
        </strong>
      )}
    </p>
  );
}

function Controls(props: { day: Day; task: DayTask; index: number; actions: DayActions }) {
  const { day, task, index, actions } = props;
  // the order is among the open tasks: a finished one has no place to move to
  const ids = day.tasks.filter((t) => !finished(t)).map(id);
  const name = task.task?.title || id(task);
  return (
    <details class="day-edit">
      <summary>Edit</summary>
      <div class="day-controls">
      <button class="link" aria-label={`Move ${name} up`} disabled={index === 0} onClick={() => actions.order(moved(ids, index, -1))}>
        ↑ Up
      </button>
      <button
        class="link"
        aria-label={`Move ${name} down`}
        disabled={index === ids.length - 1}
        onClick={() => actions.order(moved(ids, index, 1))}
      >
        ↓ Down
      </button>
      <label class="inline">
        <input type="checkbox" checked={task.yours.includes("must") && task.must} onChange={(e) => actions.must(id(task), (e.target as HTMLInputElement).checked)} />
        Must be done today
      </label>
      <label class="inline">
        Group
        <input
          list="day-groups"
          value={task.group}
          // not onChange: preact/compat, which the Zag controls load, turns that into one call per keystroke
          onChangeCapture={(e) => {
            const v = (e.target as HTMLInputElement).value.trim();
            if (v && v !== task.group) actions.group(id(task), v);
          }}
        />
      </label>
      <label class="inline grow">
        Note
        <input
          value={task.note}
          placeholder="a risk, an order, a blocker"
          onChangeCapture={(e) => {
            const v = (e.target as HTMLInputElement).value.trim();
            if (v !== task.note) actions.note(id(task), v);
          }}
        />
      </label>
      <details class="day-form">
        <summary>Move</summary>
        <form
          onSubmit={(e) => {
            e.preventDefault();
            const f = new FormData(e.target as HTMLFormElement);
            const text = (k: string) => String(f.get(k) ?? "");
            actions.move(id(task), text("reason"), text("from"), text("before"), text("to"));
          }}
        >
          <label>
            To a later date, or leave empty for the next working day
            <input name="to" type="date" min={dayAfter(day.date)} />
          </label>
          <label>
            Reason, if any
            <input name="reason" />
          </label>
          <label>
            Not before
            <input name="from" type="time" />
          </label>
          <label>
            Must land by
            <input name="before" type="time" />
          </label>
          <p class="muted small">Times are in {day.zone}, on the day it moves to.</p>
          <button type="submit">Move it</button>
        </form>
      </details>
      <details class="day-form">
        <summary>Back to candidates</summary>
        <form
          onSubmit={(e) => {
            e.preventDefault();
            actions.remove(id(task), String(new FormData(e.target as HTMLFormElement).get("reason") ?? ""));
          }}
        >
          <label>
            Reason, if any
            <input name="reason" />
          </label>
          <button type="submit">Send it back</button>
        </form>
      </details>
      </div>
    </details>
  );
}

/** Settle offers to have the task's agent settle what holds it. */
function Settle({ task, command, send }: { task: string; command: string; send: (task: string, command: string) => Promise<string> }) {
  const [said, setSaid] = useState("");
  const a = useAction(setSaid);
  return (
    <div class="action day-settle">
      <button type="button" disabled={a.busy} onClick={() => void a.run(() => send(task, command))}>
        {a.busy ? "Sending…" : "Let the agent settle it"}
      </button>
      {said && <span class="muted small"> {said}</span>}
      <Refused error={a.error} />
    </div>
  );
}

function TaskCard(props: { day: Day; task: DayTask; index: number; project: string; now: number; actions?: DayActions }) {
  const { day, task, index, project, now, actions } = props;
  const groups = day.groups.map((g) => g.name);
  const size = sizeText(task.additions, task.deletions);
  const c = task.carried;
  return (
    <li class="card day-card" id={anchor(id(task))}>
      <div class="run-head">
        <span class="day-ordinal">{finished(task) ? "✓" : index + 1}</span>
        {task.task && <TaskLink task={task.task} project={project} />}
        {finished(task) && <span class="tag checks-green">finished {ago(task.landedAt, now)}</span>}
        {task.state === DayTaskState.CLOSED && <span class="tag">closed unmerged</span>}
        {id(task) === day.next && <span class="tag day-next-tag">next</span>}
        {planned(task) && task.must && <span class="tag day-must">must today</span>}
        {task.alone && <span class="tag">deploys alone</span>}
        {task.takenOver && <span class="tag">taken over</span>}
        {task.group && (
          <span class="tag">
            <span class={`day-swatch ${groupClass(groups.indexOf(task.group))}`} />
            {task.group}
          </span>
        )}
      </div>
      {task.pr && (
        <div class="small">
          <PrLink pr={task.pr} project={project} />
          {planned(task) && task.pr.checks && <span class={`tag checks-${task.pr.checks}`}>checks {task.pr.checks}</span>}
          {planned(task) && <StaleTag source="host" />}
          {size && <span class="muted"> {size} lines</span>}
        </div>
      )}
      {planned(task) && <ServerChips task={id(task)} />}
      {c && (
        <p class="small day-carried">
          Moved from {c.from}
          {c.reason && `: ${c.reason}`}
          {(c.stage || c.next) && <span class="muted"> · then {[c.stage, c.next].filter(Boolean).join(", ")}</span>}
        </p>
      )}
      <Window task={task} now={now} />
      {task.note && !task.noteOutdated && <p class="small">{task.note}</p>}
      {task.note && task.noteOutdated && (
        <details class="small muted day-outdated">
          <summary>A note that is no longer true</summary>
          <s>{task.note}</s>
        </details>
      )}
      {task.after.length > 0 && (
        <p class="muted small">
          after <TaskList tasks={task.after} project={project} />
        </p>
      )}
      {/* a finished task keeps its steps while a declared part leaves work, or to list its earlier parts */}
      {task.progress && (planned(task) || task.progress.step !== "done" || task.progress.parts.length > 0) && (
        <TaskProgress progress={task.progress} project={project} parts />
      )}
      {/* a bundle is one card that opens to its members, each with its own steps and sign-off */}
      <Bundle members={task.members} project={project} actions={planned(task) ? actions?.bundle?.(id(task)) : undefined} />
      {planned(task) && !task.progress && task.stage && <p class="muted small">now {task.stage}</p>}
      {planned(task) &&
        (task.progress ? task.next?.command && <NextLine next={{ ...task.next, text: "" }} /> : <NextLine next={task.next} />)}
      {actions?.settle && planned(task) && task.settle && <Settle task={id(task)} command={task.settle} send={actions.settle} />}
      {actions && planned(task) && <Controls day={day} task={task} index={index} actions={actions} />}
    </li>
  );
}

/** dayAfter is the date after date, as YYYY-MM-DD: the first day a task can move to. */
export function dayAfter(date: string): string {
  const d = new Date(`${date}T00:00:00Z`);
  if (Number.isNaN(d.getTime())) return "";
  d.setUTCDate(d.getUTCDate() + 1);
  return d.toISOString().slice(0, 10);
}

/**
 * Candidates lists the head of the pool: the tasks that could join the
 * Day, closest to done first, each with its steps and why it is there.
 */
function Candidates({ day, project, actions }: { day: Day; project: string; actions?: DayActions }) {
  if (day.candidates.length === 0) return null;
  const row = (c: DayCandidate) => (
    <li key={c.task?.id} class="day-candidate">
      {c.task && <TaskLink task={c.task} project={project} />}
      {c.pr && (
        <span class="small">
          {" "}
          <PrLink pr={c.pr} project={project} />
        </span>
      )}
      {c.removed && <span class="muted small"> removed by you{c.reason && `: ${c.reason}`}</span>}
      {!c.removed && c.why?.text && <span class="muted small"> {c.why.text}</span>}
      {actions && c.task && (
        <button class="link" onClick={() => actions.add(c.task!.id)}>
          Add to today
        </button>
      )}
      {!c.removed && c.progress && <TaskProgress progress={c.progress} project={project} />}
    </li>
  );
  return (
    <div class="group" data-block="candidates">
      <h3>Candidates</h3>
      <ul class="list">{day.candidates.map(row)}</ul>
      {day.candidatesMore > 0 && (
        <p class="muted small">
          and <a href={href("/candidates", { p: project })}>{day.candidatesMore} more</a> among the candidates
        </p>
      )}
    </div>
  );
}

/**
 * DayBody is the Day below its controls. The timeline comes first, then
 * the cards in the same order with the finished ones folded away. What was
 * put off and the candidates to add follow. With no actions it is
 * read-only, as a past Day is.
 */
export function DayBody(props: {
  day: Day;
  project: string;
  now: number;
  actions?: DayActions;
  found?: TaskRef[];
  onFind?: (query: string) => void;
  /** blocks are the blocks shown, in order, or the built-in ones when unset. */
  blocks?: string[];
}) {
  const { day, project, now, actions } = props;
  const empty = day.tasks.length + day.moved.length + day.candidates.length + day.teammates.length === 0;
  const open = day.tasks.filter((t) => !finished(t));
  const done = day.tasks.filter(finished);
  const candidates = <Candidates key="candidates" day={day} project={project} actions={actions} />;
  const parts: Record<string, ComponentChildren> = {
    timeline: <Timeline key="timeline" day={day} />,
    cards: (
      <div key="cards" data-block="cards">
        <datalist id="day-groups">
          {day.groups.map((g) => (
            <option key={g.name} value={g.name} />
          ))}
        </datalist>
        {actions && day.handOrder && (
          <p class="small day-hand">
            The order is yours, so no fact moves a task.{" "}
            <button class="link" onClick={() => actions.resetOrder()}>
              Order by what is closest to done
            </button>
          </p>
        )}
        <ol class="day-cards" id="day-cards">
          {open.map((t, i) => (
            <TaskCard key={id(t)} day={day} task={t} index={i} project={project} now={now} actions={actions} />
          ))}
        </ol>
        {done.length > 0 && (
          <details class="day-finished" id="day-finished">
            <summary>{done.length} finished</summary>
            <ul class="day-cards">
              {done.map((t, i) => (
                <TaskCard key={id(t)} day={day} task={t} index={i} project={project} now={now} />
              ))}
            </ul>
          </details>
        )}
        {actions && (
          <form
            class="card form day-add"
            onSubmit={(e) => {
              e.preventDefault();
              const input = (e.target as HTMLFormElement).elements.namedItem("task") as HTMLInputElement;
              if (input.value.trim()) actions.add(input.value.trim());
              input.value = "";
            }}
          >
            <label>
              Add a task
              <input
                name="task"
                list="day-candidates"
                placeholder="a task id, or part of a title"
                onInput={(e) => props.onFind?.((e.target as HTMLInputElement).value)}
              />
            </label>
            <datalist id="day-candidates">
              {[...day.candidates.flatMap((c) => (c.task ? [c.task] : [])), ...(props.found ?? [])].map((t) => (
                <option key={t.id} value={t.id}>
                  {t.title}
                </option>
              ))}
            </datalist>
            <button type="submit">Add</button>
          </form>
        )}
      </div>
    ),
    moved: day.moved.length > 0 && (
      <div class="group" key="moved" data-block="moved">
        <h3>Moved</h3>
        <ul class="list">
          {day.moved.map((m) => (
            <li key={m.task?.id}>
              {m.task && <TaskLink task={m.task} project={project} />}
              <span class="small">
                {" "}
                to <a href={href("/day", { p: project, d: m.to })}>{m.to}</a>
                {m.reason && `: ${m.reason}`}
                {windowText(m.window) && ` · ${windowText(m.window)}`}
              </span>
            </li>
          ))}
        </ul>
      </div>
    ),
    candidates,
  };
  // left_out is the candidates' old name: a layout that names both draws them once
  const blocks = [...new Set((props.blocks ?? DAY_BLOCKS).map((b) => (b === "left_out" ? "candidates" : b)))];
  return (
    <>
      {!day.saved && (
        <p class="muted">
          No Day is saved for this date.{day.editable && " Run /f10:dashboard in the project to propose one."}
          {day.tasks.length > 0 && " These tasks were put off to it."}
        </p>
      )}
      {day.teammates.length > 0 && (
        <p class="muted small" data-teammates>
          Left out, planned earlier but a teammate's:{" "}
          {day.teammates.map((t, i) => (
            <span key={t.task?.id}>
              {i > 0 && "; "}
              {t.task && <TaskLink task={t.task} project={project} />}, {t.who}
            </span>
          ))}
        </p>
      )}
      {blocks.map((b) => parts[b])}
      {day.saved && empty && <p class="muted">Nothing is in this Day.</p>}
    </>
  );
}

/** remember keeps the Day's titles for the pages that hold an id alone. */
export function remember(proj: string, d: Day) {
  rememberTitles(
    proj,
    [...d.tasks.flatMap((t) => (t.task ? [t.task, ...t.after] : t.after)), ...d.teammates.flatMap((t) => (t.task ? [t.task] : [])), ...d.candidates.flatMap((c) => (c.task ? [c.task] : []))],
    [...d.tasks.flatMap((t) => (t.pr ? [t.pr] : [])), ...d.candidates.flatMap((c) => (c.pr ? [c.pr] : []))],
  );
}

/** DayView is the Day page. link stands in for the frame's channel under test. */
export function DayView(props: { project: string; date: string; builtin?: boolean; link?: Link }) {
  const project = props.project || bound.value || current.value || projects.value[0]?.id || "";
  const [day, setDay] = useState<Day | null>(null);
  const [error, setError] = useState("");
  const [now, setNow] = useState(Date.now());
  const [found, setFound] = useState<TaskRef[]>([]);
  const c = caller.value;
  const shown = useRef<Day | null>(null);
  shown.current = day;

  useEffect(() => {
    if (props.project && props.project !== current.value) setProject(props.project);
  }, [props.project]);

  const keep = (d: Day | undefined) => {
    if (!d) return;
    remember(project, d);
    setDay(d);
  };

  useFollow(project);

  // read with a host check on opening. After that the daemon reads the host
  // while the page is followed, and a Day row or a recorded change from the
  // stream reads the Day again with no check
  useEffect(() => {
    if (!project.trim()) return;
    let gone = false;
    setDay(null);
    const read = async (check: boolean) => {
      try {
        const res = await api.day.getDay({ project, date: props.date, check });
        if (gone) return;
        keep(res.day);
        setError("");
      } catch (e) {
        if (!gone) setError(message(e));
      }
      if (!gone) setNow(Date.now());
    };
    void read(true);
    const again = () => {
      if (shown.current) void read(false);
    };
    const stops = [dayChanged.subscribe(again), boardChanged.subscribe(again)];
    return () => {
      gone = true;
      for (const stop of stops) stop();
    };
  }, [project, props.date]);

  // the tasks an id or a title typed into "Add a task" could mean
  const [query, setQuery] = useState("");
  useEffect(() => {
    const q = query.trim();
    if (q.length < FIND_MIN || !project.trim() || !can(c, P.findTasks)) {
      setFound([]);
      return;
    }
    let gone = false;
    const t = setTimeout(() => {
      api.tasks
        .findTasks({ project, query: q })
        .then((res) => !gone && setFound(res.tasks))
        .catch(() => !gone && setFound([]));
    }, FIND_PAUSE_MS);
    return () => {
      gone = true;
      clearTimeout(t);
    };
  }, [query, project]);

  /** run makes one change: drawn at once when it can be, and put back with the error when refused. */
  const run = (call: () => Promise<{ day?: Day }>, optimistic?: Day) => {
    const before = shown.current;
    if (optimistic) setDay(optimistic);
    setError("");
    call()
      .then((res) => keep(res.day))
      .catch((e) => {
        setDay(before);
        setError(message(e));
      });
  };

  /** reread reads the Day again with no host check, after a change the Day's own calls do not answer with it. */
  const reread = () => {
    api.day
      .getDay({ project, date: props.date, check: false })
      .then((res) => keep(res.day))
      .catch((e) => setError(message(e)));
  };

  const date = day?.date ?? props.date;
  const edit = (task: string, change: Change) => api.day.editDay({ project, edit: { day: date, task, change } });

  const mayChange = !!day?.editable && can(c, P.editDay);

  /** perform makes one change a project's template asked for, with this page's project and date. */
  const perform = mayChange
    ? async (call: DayCall) => {
        const res =
          call.kind === "move"
            ? await api.day.moveTask({
                project,
                date,
                task: call.task,
                reason: call.reason,
                startClock: call.from,
                endClock: call.before,
                to: call.to ?? "",
              })
            : await edit(call.task, call.change);
        keep(res.day);
      }
    : undefined;

  const template = props.builtin ? "" : templateOf(project, "day");
  // the daemon's own word on its last read, once the page is followed
  const host = sourceOf("host");
  const asked = host?.answeredAt ?? day?.checkedAt;

  const actions: DayActions | undefined =
    day && mayChange
      ? {
          order: (ids) => {
            const by = new Map(day.tasks.map((t) => [id(t), t]));
            // the finished tasks keep their place ahead of the ones reordered
            const tasks = [...day.tasks.filter(finished), ...ids.flatMap((i) => (by.get(i) ? [by.get(i)!] : []))];
            run(() => edit("", { case: "order", value: { tasks: ids } }), { ...day, tasks, handOrder: true });
          },
          resetOrder: () => run(() => edit("", { case: "order", value: { tasks: [] } })),
          must: (task, on) => run(() => edit(task, { case: "must", value: on })),
          settle: can(c, P.forward)
            ? async (task, command) => {
                const r = await api.runs.forward({ project, task, text: command });
                return r.note ? `Sent to the agent. ${r.note}` : "Sent to the agent.";
              }
            : undefined,
          bundle: (lead) => bundleActions(project, lead, reread),
          group: (task, name) => run(() => edit(task, { case: "group", value: name })),
          note: (task, text) => run(() => edit(task, { case: "note", value: text })),
          remove: (task, reason) => run(() => edit(task, { case: "removed", value: reason })),
          add: (task) => run(() => edit(task, { case: "added", value: { task } })),
          move: (task, reason, from, before, to) =>
            run(() => api.day.moveTask({ project, date, task, reason, startClock: from, endClock: before, to: to ?? "" })),
        }
      : undefined;

  const builtinBody = day && (
    <DayBody
      day={day}
      project={project}
      now={now}
      actions={actions}
      found={found}
      onFind={setQuery}
      blocks={blocksOf(project, "day", DAY_BLOCKS, DAY_KNOWN)}
    />
  );

  return (
    <Section
      title={props.date ? `The Day of ${date}` : date ? `Today · ${date}` : "Today"}
      aside={
        day && (
          <nav class="day-nav small">
            {day.earlier && <a href={href("/day", { p: project, d: day.earlier })}>← {day.earlier}</a>}
            {props.date && <a href={href("/day", { p: project })}>Today</a>}
            {template && <a href={href("/day", { p: project, d: props.date, builtin: "1" })}>Built-in page</a>}
            {props.builtin && templateOf(project, "day") && <a href={href("/day", { p: project, d: props.date })}>Project's page</a>}
            {day.later && <a href={href("/day", { p: project, d: day.later })}>{day.later} →</a>}
          </nav>
        )
      }
    >
      {projects.value.length > 1 && !bound.value && (
        <div class="card form">
          <ProjectPicker projects={projects.value} value={project} onChange={setProject} />
        </div>
      )}
      {!props.date && <PickLine />}
      {!project.trim() && <p class="muted">Pick a project to see its Day.</p>}
      {error && <p class="error">{error}</p>}
      {!day && !error && project.trim() && <p class="muted">Loading…</p>}
      {day && (
        <p class="muted small">
          {day.zone}
          {asked && ` · host asked ${ago(asked, now)}`}
          {!day.editable && " · a past Day, read-only"}
          {!failing(host) && day.checkError && <span class="error"> · host not read: {day.checkError}</span>}
        </p>
      )}
      <SourceNotice />
      {day && template ? (
        <DayTemplate
          project={project}
          template={template}
          day={day}
          theme={dashboardOf(project)?.theme}
          read={fileReader(project)}
          perform={perform}
          builtin={builtinBody}
          builtinHref={href("/day", { p: project, d: props.date, builtin: "1" })}
          link={props.link}
        />
      ) : (
        builtinBody
      )}
    </Section>
  );
}
