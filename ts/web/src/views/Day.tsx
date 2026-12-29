import type { ComponentChildren } from "preact";
import { useEffect, useRef, useState } from "preact/hooks";

import { DayTaskState, type Day, type DayTask } from "../../../gen/f10/v1/day_pb";
import type { TaskRef } from "../../../gen/f10/v1/tasks_pb";
import { message, P } from "../api";
import { blocksOf, dashboardOf, fileReader, templateOf } from "../custom/dashboard";
import type { DayCall, DayChange } from "../custom/dayActions";
import { DayTemplate, type Link } from "../custom/host";
import { groupClass, groupRuns, moved, radius, sizeText, windowText, windowWarning } from "../day";
import { ago } from "../format";
import { href } from "../router";
import { caller, can } from "../session";
import { api, boardChanged, dayChanged, failing, project as current, projects, rememberTitles, setProject, sourceOf } from "../store";
import { NextLine } from "./Board";
import { PrLink, ProjectPicker, Section, SourceNotice, StaleTag, TaskLink, TaskList, useFollow } from "./common";
import { PickLine } from "./Pick";
import { Bar } from "./Bar";

type Change = DayChange;

/** The Day's blocks as built in, and every block it can draw. */
export const DAY_BLOCKS = ["timeline", "cards", "moved", "left_out"];
export const DAY_KNOWN = ["timeline", "cards", "moved", "left_out"];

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
  move: (task: string, reason: string, from: string, before: string) => void;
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

const STRIP_PITCH = 26;
const STRIP_HEIGHT = 30;
/** How much smaller a circle is drawn on the strip. */
const STRIP_SCALE = 0.45;

/**
 * Strip is the timeline small enough for a row of a list. It draws the same
 * circles with no arcs, numbers or legend, and all of it is one link to href.
 */
function Strip({ day, href }: { day: Day; href: string }) {
  const tasks = day.tasks;
  const groups = day.groups.map((g) => g.name);
  const x = (i: number) => STRIP_PITCH / 2 + i * STRIP_PITCH;
  const y = STRIP_HEIGHT / 2;
  const done = tasks.reduce((last, t, i) => (finished(t) ? i : last), -1);
  const width = tasks.length * STRIP_PITCH;
  return (
    <a class="day-strip" href={href} aria-label="Open this Day">
      <svg viewBox={`0 0 ${width} ${STRIP_HEIGHT}`} width={width} height={STRIP_HEIGHT} role="img" aria-label="The Day in order">
        <line class="day-rail" x1={x(0)} y1={y} x2={x(tasks.length - 1)} y2={y} />
        {done >= 0 && <line class="day-rail done" x1={x(0)} y1={y} x2={x(done)} y2={y} />}
        {tasks.map((t, i) => {
          const r = Math.max(4, radius(t.additions + t.deletions) * STRIP_SCALE);
          const state = finished(t) ? "finished" : planned(t) ? "planned" : "closed";
          return (
            <g key={id(t)}>
              {id(t) === day.next && <circle class="day-next" cx={x(i)} cy={y} r={r + 3} />}
              <circle class={`day-dot ${state} ${groupClass(groups.indexOf(t.group))}`} data-state={state} cx={x(i)} cy={y} r={r}>
                <title>{[t.task?.title || id(t), state].join(" · ")}</title>
              </circle>
            </g>
          );
        })}
      </svg>
    </a>
  );
}

/**
 * Timeline draws the Day in order, a column per task: its circle, then its
 * place and its short name. A circle is sized by the task's change and
 * coloured by its group, whose name spans its tasks above them. An arc joins
 * a task to one it waits on. A finished task is filled and the next one is
 * ringed. The columns share the box's width, and scroll sideways past it.
 */
export function Timeline({ day, compact }: { day: Day; compact?: string }) {
  const tasks = day.tasks;
  if (tasks.length === 0) return null;
  const groups = day.groups.map((g) => g.name);
  if (compact) return <Strip day={day} href={compact} />;
  const n = tasks.length;
  // the lines are drawn in columns across and pixels down, stretched over the columns
  const x = (i: number) => i + 0.5;
  const at = new Map(tasks.map((t, i) => [id(t).toUpperCase(), i]));
  // the finished part: from the start through the last finished task
  const done = tasks.reduce((last, t, i) => (finished(t) ? i : last), -1);
  return (
    <div class="day-timeline">
      <div class="day-track" style={`--n:${n}`} aria-label="The Day in order">
        {groupRuns(tasks.map((t) => t.group)).map((run) => {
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
              {run.name}
            </div>
          );
        })}
        <svg class="day-lines" viewBox={`0 0 ${n} ${ROW}`} preserveAspectRatio="none" height={ROW} aria-hidden="true">
          <line class="day-rail" x1={x(0)} y1={RAIL} x2={x(n - 1)} y2={RAIL} />
          {done >= 0 && <line class="day-rail done" data-through={done} x1={x(0)} y1={RAIL} x2={x(done)} y2={RAIL} />}
          {tasks.flatMap((t, i) =>
            t.after.flatMap((a) => {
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
        {tasks.map((t, i) => {
          const r = radius(t.additions + t.deletions);
          const title = t.task?.title ?? "";
          const size = sizeText(t.additions, t.deletions);
          const state = finished(t) ? "finished" : planned(t) ? "planned" : "closed";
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
                <span class="day-ordinal">{i + 1}</span>
                {t.label || title || id(t)}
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
  const ids = day.tasks.map(id);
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
        Group
        <input
          list="day-groups"
          value={task.group}
          onChange={(e) => {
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
          onChange={(e) => {
            const v = (e.target as HTMLInputElement).value.trim();
            if (v !== task.note) actions.note(id(task), v);
          }}
        />
      </label>
      <details class="day-form">
        <summary>Move to tomorrow</summary>
        <form
          onSubmit={(e) => {
            e.preventDefault();
            const f = new FormData(e.target as HTMLFormElement);
            actions.move(id(task), String(f.get("reason") ?? ""), String(f.get("from") ?? ""), String(f.get("before") ?? ""));
          }}
        >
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
          <p class="muted small">Times are in {day.zone}, on the next working day.</p>
          <button type="submit">Move it</button>
        </form>
      </details>
      <details class="day-form">
        <summary>Remove</summary>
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
          <button type="submit">Remove from the Day</button>
        </form>
      </details>
      </div>
    </details>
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
        <span class="day-ordinal">{index + 1}</span>
        {task.task && <TaskLink task={task.task} project={project} />}
        {finished(task) && <span class="tag checks-green">finished {ago(task.landedAt, now)}</span>}
        {task.state === DayTaskState.CLOSED && <span class="tag">closed unmerged</span>}
        {id(task) === day.next && <span class="tag day-next-tag">next</span>}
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
      {c && (
        <p class="small day-carried">
          Moved from {c.from}
          {c.reason && `: ${c.reason}`}
          {(c.stage || c.next) && <span class="muted"> · then {[c.stage, c.next].filter(Boolean).join(", ")}</span>}
        </p>
      )}
      <Window task={task} now={now} />
      {task.note && <p class="small">{task.note}</p>}
      {task.after.length > 0 && (
        <p class="muted small">
          after <TaskList tasks={task.after} project={project} />
        </p>
      )}
      {/* a finished task keeps its bar while a declared part leaves work, or to list its earlier parts */}
      {task.progress && (planned(task) || task.progress.step !== "done" || task.progress.parts.length > 0) && (
        <Bar progress={task.progress} project={project} parts />
      )}
      {planned(task) && !task.progress && task.stage && <p class="muted small">now {task.stage}</p>}
      {planned(task) &&
        (task.progress ? task.next?.command && <NextLine next={{ ...task.next, text: "" }} /> : <NextLine next={task.next} />)}
      {actions && planned(task) && <Controls day={day} task={task} index={index} actions={actions} />}
    </li>
  );
}

/**
 * DayBody is the Day below its controls: the timeline, the cards in the
 * same order, then what was put off and what was left out. With no actions
 * it is read-only, as a past Day is.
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
  const empty = day.tasks.length + day.moved.length + day.leftOut.length === 0;
  const parts: Record<string, ComponentChildren> = {
    timeline: <Timeline key="timeline" day={day} />,
    cards: (
      <div key="cards" data-block="cards">
        <datalist id="day-groups">
          {day.groups.map((g) => (
            <option key={g.name} value={g.name} />
          ))}
        </datalist>
        <ol class="day-cards">
          {day.tasks.map((t, i) => (
            <TaskCard key={id(t)} day={day} task={t} index={i} project={project} now={now} actions={actions} />
          ))}
        </ol>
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
              {[...day.leftOut.flatMap((o) => (o.task ? [o.task] : [])), ...(props.found ?? [])].map((t) => (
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
    left_out: day.leftOut.length > 0 && (
      <div class="group" key="left_out" data-block="left_out">
        <h3>Left out</h3>
        <ul class="list">
          {day.leftOut.map((o) => (
            <li key={o.task?.id}>
              {o.task && <TaskLink task={o.task} project={project} />}
              <span class="small">
                {" "}
                {o.reason || "no reason given"}
                {o.yours && <span class="muted"> · removed by you</span>}
              </span>
              {actions && o.task && (
                <button class="link" onClick={() => actions.add(o.task!.id)}>
                  Add to the Day
                </button>
              )}
            </li>
          ))}
        </ul>
      </div>
    ),
  };
  return (
    <>
      {!day.saved && (
        <p class="muted">
          No Day is saved for this date.{day.editable && " Run /f10:dashboard in the project to propose one."}
          {day.tasks.length > 0 && " These tasks were put off to it."}
        </p>
      )}
      {(props.blocks ?? DAY_BLOCKS).map((b) => parts[b])}
      {day.saved && empty && <p class="muted">Nothing is in this Day.</p>}
    </>
  );
}

/** remember keeps the Day's titles for the pages that hold an id alone. */
export function remember(proj: string, d: Day) {
  rememberTitles(
    proj,
    [...d.tasks.flatMap((t) => (t.task ? [t.task, ...t.after] : t.after)), ...d.leftOut.flatMap((o) => (o.task ? [o.task] : []))],
    d.tasks.flatMap((t) => (t.pr ? [t.pr] : [])),
  );
}

/** DayView is the Day page. link stands in for the frame's channel under test. */
export function DayView(props: { project: string; date: string; builtin?: boolean; link?: Link }) {
  const project = props.project || current.value || projects.value[0]?.id || "";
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

  const date = day?.date ?? props.date;
  const edit = (task: string, change: Change) => api.day.editDay({ project, edit: { day: date, task, change } });

  const mayChange = !!day?.editable && can(c, P.editDay);

  /** perform makes one change a project's template asked for, with this page's project and date. */
  const perform = mayChange
    ? async (call: DayCall) => {
        const res =
          call.kind === "move"
            ? await api.day.moveTask({ project, date, task: call.task, reason: call.reason, startClock: call.from, endClock: call.before })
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
            const tasks = ids.flatMap((i) => (by.get(i) ? [by.get(i)!] : []));
            run(() => edit("", { case: "order", value: { tasks: ids } }), { ...day, tasks });
          },
          group: (task, name) => run(() => edit(task, { case: "group", value: name })),
          note: (task, text) => run(() => edit(task, { case: "note", value: text })),
          remove: (task, reason) => run(() => edit(task, { case: "removed", value: reason })),
          add: (task) => run(() => edit(task, { case: "added", value: { task } })),
          move: (task, reason, from, before) =>
            run(() => api.day.moveTask({ project, date, task, reason, startClock: from, endClock: before })),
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
      title={date ? `The Day · ${date}` : "The Day"}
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
      {projects.value.length > 1 && (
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
