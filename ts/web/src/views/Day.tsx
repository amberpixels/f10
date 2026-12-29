import type { ComponentChildren } from "preact";
import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";

import { CardActionKind } from "../../../gen/f10/v1/artifacts_pb";
import type { Day, DayTask } from "../../../gen/f10/v1/day_pb";
import { StartMode } from "../../../gen/f10/v1/runs_pb";
import type { TaskRef } from "../../../gen/f10/v1/tasks_pb";
import { message, P, refusal, type Refusal } from "../api";
import { blocksOf, dashboardOf, fileReader, templateOf } from "../custom/dashboard";
import type { DayCall, DayChange } from "../custom/dayActions";
import { DayTemplate, type Link } from "../custom/host";
import { anchor, dateIn, finished, longDate, moved, moveLabel, planned, shortDate, taskId as id, windowLine } from "../day";
import { sameProject } from "../format";
import { Button, KeyLink } from "../kit/Button";
import { EmptyState } from "../kit/EmptyState";
import { Fold } from "../kit/Fold";
import { Notice } from "../kit/Notice";
import { href } from "../router";
import { caller, can } from "../session";
import { useFind, useKeys } from "../shell/keys";
import { api, askProject, boardChanged, dayChanged, failing, openAsks, rememberTitles, runs, sourceOf } from "../store";
import { Bundle, type BundleActions } from "../task/Bundle";
import { TaskLink } from "../task/links";
import { asksYou } from "../task/move";
import { sideOf } from "../task/progress";
import { TaskList } from "../task/TaskList";
import { TaskRow } from "../task/TaskRow";
import { actionOf, type May, moveKey, nextOf } from "../today/action";
import { AddTask } from "../today/AddTask";
import { DayBlocks } from "../today/DayBlocks";
import { DayFinish, offers } from "../today/DayFinish";
import { rowLines } from "../today/lines";
import { MergeRail } from "../today/MergeRail";
import { NextTask, OldNote } from "../today/NextTask";
import { type Draft, TaskEdit } from "../today/TaskEdit";
import "../today/today.css";
import { listView, timelineView } from "../today/view";
import { ViewOptions } from "../today/ViewOptions";
import { bundleActions } from "./bundle";
import { SourceNotice } from "./common";
import { useFinish } from "./finish";
import { PickLine } from "./Pick";
import { fileHref, waitsOf } from "./Task";

/** The Day's blocks as built in, and every block it can draw. */
export const DAY_BLOCKS = ["timeline", "cards", "moved", "candidates"];
/** left_out is the candidates' old name, which a project's layout may still use. */
export const DAY_KNOWN = ["timeline", "cards", "moved", "candidates", "left_out"];

/** The shortest text the ledger is asked for a task to add, and how long typing must pause first. */
const FIND_MIN = 2;
const FIND_PAUSE_MS = 300;

/** How often the page's clock moves, for a window that is about to close and for midnight. */
const TICK_MS = 60_000;

/** How long a command that was sent stands in place of its key while nothing changes. */
const SENT_MS = 2 * 60_000;

/** How long a place the focus should go to is waited for. */
const FOCUS_MS = 1000;

/** What a person can change in a Day. Each is one call, and rejects with why it was refused. */
export type DayActions = {
  order: (ids: string[]) => Promise<unknown>;
  /** resetOrder gives a hand order back to the facts. */
  resetOrder: () => Promise<unknown>;
  group: (task: string, name: string) => Promise<unknown>;
  note: (task: string, text: string) => Promise<unknown>;
  /** must sets or clears the person's word that the task is for this date. */
  must: (task: string, on: boolean) => Promise<unknown>;
  remove: (task: string, reason: string) => Promise<unknown>;
  add: (task: string) => Promise<unknown>;
  /** move puts the task off to the date to, the next working day when it is empty, and answers the day it went to. */
  move?: (task: string, reason: string, from: string, before: string, to?: string) => Promise<string>;
};

/** What a person can do with the Day's tasks themselves, each unset where they may not. */
export type TaskWork = {
  answer?: boolean;
  finish?: boolean;
  /** forward sends the task's agent a command, and answers what the delivery said beyond that. */
  forward?: (task: string, command: string) => Promise<string>;
  start?: (task: string) => Promise<unknown>;
  /** bundle is what the person can do to the bundle a task leads and to its sign-offs. */
  bundle?: (lead: string) => BundleActions | undefined;
};

/** countLine is whose move the Day's open tasks are, in one sentence. */
export function countLine(tasks: DayTask[]): string {
  const open = tasks.filter((t) => !finished(t));
  if (open.length === 0) return "";
  const n = { you: 0, agent: 0, wait: 0, none: 0 };
  for (const t of open) n[sideOf(t.progress, true)]++;
  const one = (k: number, single: string, many: string) => (k > 0 ? `${k} ${k === 1 ? single : many}` : "");
  const parts = [
    one(n.you, "task needs you", "tasks need you") || "Nothing needs you",
    one(n.agent, "is with an agent", "are with agents"),
    one(n.wait, "waits on others", "wait on others"),
    one(n.none, "has no known move", "have no known move"),
  ];
  return `${parts.filter(Boolean).join(", ")}.`;
}

/** A Pin keeps a task where it stood when something was opened on it, so a live update moves nothing under the pointer. */
type Pin = { task: DayTask; place: "next" | "list" };

const pinnedTo = (pin: Pin | null, t: DayTask) => !!pin && id(pin.task) === id(t);

/**
 * DayBody is the Day below its title. What is open, typed, sent or refused
 * is held here by task and not in a row, because a live update draws rows
 * anew. With no actions and no work it is read-only, as a past Day is.
 */
export function DayBody(props: {
  day: Day;
  project: string;
  now: number;
  actions?: DayActions;
  work?: TaskWork;
  /** onFinished runs once a finish went through, so the Day is read again. */
  onFinished?: () => void;
  /** blocks are the blocks shown, in order, or the built-in ones when unset. */
  blocks?: string[];
}) {
  const { day, project, now, actions, work } = props;
  const date = dateIn(day.zone, now);
  const today = day.date === date ? "today" : "this day";

  const [edit, setEdit] = useState<Pin | null>(null);
  const [draft, setDraft] = useState<Draft>({});
  const [finishPin, setFinishPin] = useState<Pin | null>(null);
  const [refused, setRefused] = useState<{ task: string; at: "act" | "edit"; error: Refusal } | null>(null);
  const [said, setSaid] = useState<{ text: ComponentChildren } | null>(null);
  // a command that was sent, until the task's move changes
  const [sent, setSent] = useState<Record<string, { key: string; word: string; at: number }>>({});
  // finished from this page, before the Day says so
  const [landed, setLanded] = useState<string[]>([]);
  const [running, setRunning] = useState<string[]>([]);
  const calls = useRef(new Set<string>());
  const editing = useRef("");
  editing.current = edit ? id(edit.task) : "";

  const nameOf = (task: string) => <TaskLink task={{ id: task }} project={project} inline />;
  const tell = (task: string, text: string) =>
    setSaid({
      text: (
        <>
          {nameOf(task)}
          {text}
        </>
      ),
    });

  const finish = useFinish(project, (task, text) => {
    setLanded((l) => [...l, task]);
    tell(task, `: ${text}`);
    props.onFinished?.();
  });
  const finishing = finish.finishing;

  /** call makes one change, and drops a second of its kind while it runs. A refusal stands where the change was made. */
  const call = async (task: string, what: string, at: "act" | "edit", f: () => Promise<unknown>): Promise<boolean> => {
    const key = `${what} ${task}`;
    if (calls.current.has(key)) return false;
    calls.current.add(key);
    setRunning([...calls.current]);
    setRefused(null);
    setSaid(null);
    try {
      await f();
      return true;
    } catch (e) {
      setRefused({ task, at, error: refusal(e) });
      return false;
    } finally {
      calls.current.delete(key);
      setRunning([...calls.current]);
    }
  };
  const busy = (what: string, task: string) => running.includes(`${what} ${task}`);

  // A draw can take away or move what holds the focus. It goes where the last act says.
  const focus = useRef<{ to: () => HTMLElement | null | undefined; until: number } | null>(null);
  // a place that never comes is forgotten, or it would take the focus from something later
  const focusOn = (to: () => HTMLElement | null | undefined) => (focus.current = { to, until: Date.now() + FOCUS_MS });
  useLayoutEffect(() => {
    if (!focus.current) return;
    const to = Date.now() < focus.current.until ? focus.current.to() : null;
    if (!to && Date.now() < focus.current.until) return;
    focus.current = null;
    to?.focus();
  });
  const keyOf = (task: string, name: string) => document.getElementById(anchor(task))?.querySelector<HTMLElement>(`[data-key="${name}"]`);
  const note = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (said) note.current?.focus();
  }, [said]);

  // a move that changed is a new one, and what was sent for the old one says nothing of it.
  // One that stays for minutes did nothing, and can be sent again
  const moves = day.tasks.map(moveKey).join();
  useEffect(() => {
    setSent((s) => {
      const left = Object.entries(s).filter(([task, { key, at }]) => Date.now() - at < SENT_MS && day.tasks.some((t) => id(t) === task && moveKey(t) === key));
      return left.length === Object.keys(s).length ? s : Object.fromEntries(left);
    });
  }, [moves, now]);

  const looking = !!finishing && !!finishPin && id(finishPin.task) === finishing.task;
  // while a finish runs its task stays, whatever the Day says of it meanwhile
  const open = day.tasks.flatMap((t) => {
    if (looking && pinnedTo(finishPin, t) && (finishing!.busy || !finished(t))) return [{ ...t, progress: finishPin!.task.progress, state: finishPin!.task.state }];
    if (finished(t)) return [];
    return [pinnedTo(edit, t) && planned(t) ? { ...t, progress: edit!.task.progress } : t];
  });
  const done = day.tasks.filter((t) => finished(t) && !open.some((o) => id(o) === id(t)));
  const order = day.tasks.filter((t) => !finished(t)).map(id);
  const names = (list: DayTask[]) => new Set(list.map((t) => id(t).toUpperCase()));

  const stands = (pin: Pin | null, place: Pin["place"]) => (pin?.place === place ? open.filter((t) => pinnedTo(pin, t)) : []);
  const pins = [looking ? finishPin : null, edit];
  const next = day.editable
    ? (pins.flatMap((p) => stands(p, "next"))[0] ??
      nextOf(open, [...pins.flatMap((p) => stands(p, "list")), ...open.filter((t) => landed.includes(id(t)))]))
    : undefined;
  const rest = open.filter((t) => t !== next);

  const may: May = { answer: work?.answer, finish: work?.finish, forward: !!work?.forward, start: !!work?.start };
  const asked = (task: string) =>
    (openAsks.value ?? []).some((a) => a.labels.task?.toLowerCase() === task.toLowerCase() && sameProject(askProject(a), project));
  // a task that is being edited is drawn with the move it had, and acted on with the one it has
  const fresh = (t: DayTask) => day.tasks.find((d) => id(d) === id(t)) ?? t;
  const actionFor = (t: DayTask) => (landed.includes(id(t)) ? undefined : actionOf(fresh(t), may, asked(id(t))));

  const place = (t: DayTask): Pin["place"] => (t === next ? "next" : "list");
  const openFinish = (t: DayTask) => {
    if (finishing?.busy) return;
    setSaid(null);
    setRefused(null);
    setFinishPin({ task: t, place: place(t) });
    void finish.open(id(t));
  };
  const closeFinish = (task: string) => {
    focusOn(() => keyOf(task, "act") ?? keyOf(task, "edit"));
    finish.close();
  };
  const openEdit = (t: DayTask) => {
    if (editing.current === id(t)) return closeEdit(id(t));
    setSaid(null);
    setRefused(null);
    setDraft({});
    setEdit({ task: t, place: place(t) });
    focusOn(() => document.getElementById(anchor(id(t)))?.querySelector<HTMLElement>(".f-edit button:not(:disabled), .f-edit input"));
  };
  const closeEdit = (task: string) => {
    // leaving a field saves it, so the focus goes first
    keyOf(task, "edit")?.focus();
    setEdit(null);
    setDraft({});
  };

  // where only a person merges, the key says so before it is pressed
  const [forge, setForge] = useState("");
  const action = next && actionFor(next);
  const merging = next && action?.kind === "finish" && action.merges ? id(next) : "";
  useEffect(() => {
    if (!merging) return;
    let gone = false;
    api.artifacts
      .getTaskCard({ project, task: merging })
      .then(({ card }) => !gone && setForge(card && offers(card, CardActionKind.OPEN_PR) ? merging : ""))
      .catch(() => {}); // the confirmation reads it again, and says why it cannot
    return () => {
      gone = true;
    };
  }, [merging, project]);
  const byHand = !!merging && forge === merging;

  const shown = [...new Set((props.blocks ?? DAY_BLOCKS).map((b) => (b === "left_out" ? "candidates" : b)))];
  const canMerge = !!merging && !byHand && !finishing && shown.includes("cards");
  useKeys(canMerge ? [{ key: "M", label: "Merge the next one", run: () => next && openFinish(next) }] : []);

  const keyFor = (t: DayTask) => {
    const task = id(t);
    const look = t === next ? ({ kind: "primary", size: "large" } as const) : {};
    if (landed.includes(task)) return <span class="f-ok">Finished</span>;
    if (looking && finishing!.task === task) return undefined;
    if (sent[task]?.key === moveKey(fresh(t)))
      return (
        <span class="f-muted" role="status" tabIndex={-1} data-key="sent">
          {sent[task].word}
        </span>
      );
    const a = actionFor(t);
    switch (a?.kind) {
      case "answer":
        return (
          <KeyLink {...look} href={href("/task", { p: project, t: task })} data-key="act" aria-label={`Answer the question about ${task}`}>
            {a.label}
          </KeyLink>
        );
      case "finish":
        if (t === next && byHand && t.pr?.url)
          return (
            <KeyLink {...look} href={t.pr.url} out data-key="act">
              Open PR to merge it
            </KeyLink>
          );
        return (
          <Button {...look} disabled={!!finishing?.busy} data-key="act" aria-label={`${a.label}: ${task}`} onClick={() => openFinish(t)}>
            {a.label}
          </Button>
        );
      case "start":
      case "send": {
        const act = async () => {
          const key = moveKey(fresh(t));
          let more = "";
          const taken = await call(task, "act", "act", async () => {
            if (a.kind === "start") await work!.start!(task);
            else more = await work!.forward!(task, a.command);
          });
          if (!taken) return;
          setSent((s) => ({ ...s, [task]: { key, word: a.kind === "start" ? "Started" : "Sent to the agent", at: Date.now() } }));
          if (more) tell(task, `: ${more}`);
          else focusOn(() => keyOf(task, "sent"));
        };
        return (
          <Button {...look} busy={busy("act", task)} data-key="act" aria-label={`${a.label}: ${task}`} onClick={() => void act()}>
            {a.label}
          </Button>
        );
      }
    }
    // the panel has a way on, except for a device that may only read and where the agent waits for an answer this page cannot give
    if (t === next && Object.values(may).some(Boolean) && t.pr?.url && !asked(task) && !asksYou(fresh(t).progress))
      return (
        <KeyLink {...look} href={t.pr.url} out data-key="act">
          Open PR
        </KeyLink>
      );
    return undefined;
  };

  const moveTo = (task: string, at: "act" | "edit", ...how: [string, string, string, string?]) => {
    let to = "";
    void call(task, "move", at, async () => {
      to = await actions!.move!(task, ...how);
    }).then((taken) => {
      if (!taken) return;
      if (editing.current === task) setEdit(null);
      tell(task, ` is moved to ${to ? longDate(to, date) : "the next working day"}.`);
    });
  };

  const refusedOf = (task: string, at: "act" | "edit") =>
    refused?.task === task && refused.at === at ? (
      <Notice tone="bad" fix={refused.error.fix && `Fix: ${refused.error.fix}`}>
        {refused.error.reason}
      </Notice>
    ) : undefined;

  const step = (task: string, by: number) => {
    // the row moves in the page, which takes the focus off the key that was pressed
    const key = document.activeElement as HTMLButtonElement | null;
    const back = () => {
      focusOn(() => (key?.isConnected && !key.disabled ? key : key?.parentElement?.querySelector<HTMLElement>("button:not(:disabled)")));
    };
    back();
    void call("", "order", "edit", () => actions!.order(moved(order, order.indexOf(task), by))).then(back);
  };

  // text that was changed again while it was being saved, by what it is of
  const later = useRef(new Map<string, string>());
  /** saveText saves a group or a note, the newest text last. What is typed stays until that very text is saved. */
  const saveText = async (task: string, what: "group" | "note", text: string): Promise<void> => {
    const key = `${what} ${task}`;
    if (calls.current.has(key)) return void later.current.set(key, text);
    const taken = await call(task, what, "edit", () => actions![what](task, text));
    if (taken && editing.current === task) setDraft((d) => (d[what]?.trim() === text ? { ...d, [what]: undefined } : d));
    const newer = later.current.get(key);
    later.current.delete(key);
    if (newer !== undefined && newer !== text) await saveText(task, what, newer);
  };

  const editOf = (t: DayTask) => {
    const task = id(t);
    if (!actions || !pinnedTo(edit, t) || !planned(t)) return undefined;
    return (
      <TaskEdit
        task={t}
        must={t.yours.includes("must") && t.must}
        place={order.indexOf(task) + 1}
        of={order.length}
        date={day.date}
        zone={day.zone}
        today={today}
        groups={day.groups}
        draft={draft}
        patch={(o) => editing.current === task && setDraft((d) => ({ ...d, ...o }))}
        busy={(what) => busy(what, what === "order" ? "" : task)}
        refused={refusedOf(task, "edit") ?? refusedOf("", "edit")}
        onClose={() => closeEdit(task)}
        edits={{
          earlier: () => step(task, -1),
          later: () => step(task, 1),
          must: (on) => void call(task, "must", "edit", () => actions.must(task, on)),
          group: (name) => void saveText(task, "group", name),
          note: (text) => void saveText(task, "note", text),
          move: actions.move && ((reason, from, before, to) => moveTo(task, "edit", reason, from, before, to)),
          remove: (reason) =>
            void call(task, "remove", "edit", () => actions.remove(task, reason)).then((taken) => {
              if (!taken) return;
              setEdit(null);
              tell(task, " is back among the candidates.");
            }),
        }}
      />
    );
  };

  const drawn = (task: string) => open.some((t) => id(t) === task);

  /** under is what stands open below a task, with why its key was refused. */
  const under = (t: DayTask) => {
    const task = id(t);
    const card = finishing?.card;
    const parts = [
      t !== next && t.note && t.noteOutdated && <OldNote key="note" task={t} />,
      t.members.length > 1 && <Bundle key="bundle" members={t.members} project={project} actions={planned(t) ? work?.bundle?.(task) : undefined} />,
      editOf(t),
      looking && finishing!.task === task && drawn(task) && (
        <DayFinish
          key="finish"
          finishing={finishing!}
          project={project}
          handoff={card?.handoff && fileHref(project, task, card.handoff)}
          waits={waitsOf(card)}
          onConfirm={() => void finish.confirm()}
          onLook={() => void finish.open(task)}
          onClose={() => closeFinish(task)}
        />
      ),
      refusedOf(task, "act"),
    ].filter(Boolean);
    return parts.length > 0 ? <>{parts}</> : undefined;
  };

  const landedIds = names(done);
  const why = (group: string) => day.groups.find((g) => g.name === group)?.reason;
  const lines = (t: DayTask, noted = false) => rowLines(t, { project, now, landed: landedIds, today, why, noted });
  const canEdit = (t: DayTask) => (actions && planned(t) && !landed.includes(id(t)) ? () => openEdit(t) : undefined);

  // what was refused or said of a task that is no longer there to say it under
  const lost =
    finishing?.error && !(looking && drawn(finishing.task))
      ? { task: finishing.task, error: finishing.error, close: finish.close }
      : refused && !(refused.at === "act" ? drawn(refused.task) : edit && (refused.task === "" || refused.task === id(edit.task)) && drawn(id(edit.task)))
        ? { task: refused.task, error: refused.error, close: () => setRefused(null) }
        : null;

  // the list takes copies marked as the reader's, and everything here the Day's own
  const rows = rest.map((t) => ({ ...t, mine: true }));
  const own = (t: { task?: { id: string } }) => rest.find((o) => id(o) === (t.task?.id ?? ""))!;

  const parts: Record<string, ComponentChildren> = {
    timeline: timelineView.now.value === "blocks" ? <DayBlocks key="blocks" day={day} project={project} /> : <MergeRail key="line" day={day} project={project} />,
    cards: (
      <div key="cards" class="f-day-tasks" data-block="cards">
        {next && (
          <NextTask
            task={next}
            project={project}
            first={id(next) === day.next}
            why={why(next.group)}
            lines={lines(next, true)}
            action={keyFor(next)}
            later={
              actions?.move &&
              !landed.includes(id(next)) &&
              !(looking && finishing!.task === id(next)) && (
                <Button kind="quiet" size="large" busy={busy("move", id(next))} onClick={() => moveTo(id(next), "act", "", "", "")}>
                  {moveLabel(day.date, date)}
                </Button>
              )
            }
            onEdit={canEdit(next)}
            editing={pinnedTo(edit, next)}
          >
            {under(next)}
          </NextTask>
        )}
        {(rest.length > 0 || (actions && day.handOrder)) && (
          <section id="day-cards">
            {rest.length > 0 && <h2 class="part">{next ? `The rest of ${today}` : today === "today" ? "Today's tasks" : "This day's tasks"}</h2>}
            {actions && day.handOrder && (
              <p class="line f-muted">
                The order is yours, so no fact moves a task.
                <Button kind="quiet" busy={busy("order", "")} onClick={() => void call("", "order", "act", actions.resetOrder)}>
                  Order by what is closest to done
                </Button>
              </p>
            )}
            <TaskList
              tasks={rows}
              flat={listView.now.value === "order"}
              project={project}
              id={(t) => anchor(t.task?.id ?? "")}
              lines={(t) => lines(own(t))}
              action={(t) => keyFor(own(t))}
              onEdit={(t) => canEdit(own(t))}
              editing={(t) => pinnedTo(edit, own(t))}
            >
              {(t) => under(own(t))}
            </TaskList>
          </section>
        )}
        {done.length > 0 && (
          <Fold id="day-finished" summary={`${done.length} merged${today === "today" ? " today" : ""}`}>
            <ul class="f-tasks">
              {done.map((t) => (
                <TaskRow key={id(t)} id={anchor(id(t))} item={{ task: t.task, pr: t.pr, progress: t.progress, mine: true }} project={project} lines={lines(t)}>
                  {under(t)}
                </TaskRow>
              ))}
            </ul>
          </Fold>
        )}
      </div>
    ),
    moved: day.moved.length > 0 && (
      <section key="moved" data-block="moved">
        <h2 class="part">Moved off {today}</h2>
        <ul class="f-tasks">
          {day.moved.map((m) => {
            const when = windowLine(m.window, 0).text;
            return (
              m.task && (
                <li key={m.task.id} class="f-row">
                  <TaskLink task={m.task} project={project}>
                    <span class="f-muted">
                      To{" "}
                      <a class="f-ref" href={href("/day", { p: project, d: m.to })}>
                        {shortDate(m.to)}
                      </a>
                      {m.reason && `: ${m.reason}`}
                      {when && `. ${when}`}
                    </span>
                  </TaskLink>
                </li>
              )
            );
          })}
        </ul>
      </section>
    ),
    candidates: <Pool key="candidates" day={day} project={project} today={today} />,
  };

  return (
    <div class="f-day">
      {said && (
        <div ref={note} class="said" tabIndex={-1}>
          <Notice tone="ok">{said.text}</Notice>
        </div>
      )}
      {lost && (
        <Notice
          tone="bad"
          fix={lost.error.fix && `Fix: ${lost.error.fix}`}
          action={
            <Button kind="quiet" onClick={lost.close}>
              Close
            </Button>
          }
        >
          {lost.task && <>{nameOf(lost.task)}: </>}
          {lost.error.reason}
        </Notice>
      )}
      <Nothing day={day} today={today} />
      {day.teammates.length > 0 && (
        <p class="line f-muted" data-teammates>
          Left out, planned earlier but a teammate's:{" "}
          {day.teammates.map((t, i) => (
            <span key={t.task?.id}>
              {i > 0 && "; "}
              {t.task && <TaskLink task={t.task} project={project} inline />}, {t.who}
            </span>
          ))}
        </p>
      )}
      {shown.map((b) => parts[b])}
    </div>
  );
}

/** Nothing says why a Day has no open task, or that nobody saved a plan for it. */
function Nothing({ day, today }: { day: Day; today: string }) {
  const how = day.editable && <p>Run /f10:dashboard in the project to propose one, or add a task by its id or title.</p>;
  if (day.tasks.length === 0)
    return day.saved ? (
      <EmptyState title={`Nothing is planned for ${today}`}>{day.editable && <p>Add a task by its id or title.</p>}</EmptyState>
    ) : (
      <EmptyState title="No plan is saved for this day">{how}</EmptyState>
    );
  if (!day.saved) return <p class="line f-muted">No plan is saved for this day. These tasks were moved to it.</p>;
  if (day.tasks.every(finished)) return <EmptyState title={`Everything planned for ${today} is merged`} />;
  return null;
}

/** Pool is the way to the tasks that could join the Day, with their count. */
function Pool({ day, project, today }: { day: Day; project: string; today: string }) {
  const n = day.candidates.filter((c) => !c.removed).length + day.candidatesMore;
  if (n === 0) return null;
  return (
    <p class="line" data-block="candidates">
      <a href={href("/candidates", { p: project })}>{n === 1 ? "1 candidate" : `${n} candidates`}</a> could join {today}.
    </p>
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

/** runsOf changes when a run of one of the Day's tasks starts, moves on, asks or stops. It is null before the runs are read. */
function runsOf(day: Day | null, project: string): string | null {
  if (!day || !runs.value) return null;
  const tasks = new Set(day.tasks.flatMap((t) => [t, ...t.members]).map((t) => t.task?.id.toUpperCase()));
  return JSON.stringify(
    runs.value.flatMap(({ run: r }) =>
      r && tasks.has(r.task.toUpperCase()) && sameProject(r.root, project) ? [[r.task, r.capture, r.plan, r.ship, r.leaf, r.ask !== ""]] : [],
    ),
  );
}

/** DayView is the Day page. link stands in for the frame's channel under test. */
export function DayView(props: { project: string; date: string; builtin?: boolean; link?: Link }) {
  // another day is another page, with nothing open or typed carried over
  return <OneDay key={`${props.project} ${props.date}`} {...props} />;
}

function OneDay(props: { project: string; date: string; builtin?: boolean; link?: Link }) {
  const { project } = props;
  const [day, setDay] = useState<Day | null>(null);
  const [error, setError] = useState("");
  const [now, setNow] = useState(Date.now());
  const [found, setFound] = useState<TaskRef[]>([]);
  const c = caller.value;
  const shown = useRef<Day | null>(null);
  shown.current = day;

  const keep = (d: Day | undefined) => {
    if (!d) return;
    remember(project, d);
    setDay(d);
  };

  // A read can take seconds. One runs at a time, with one more after it for
  // whatever moved meanwhile, and one that a change overtook is read again:
  // its Day is from before the change.
  const changed = useRef(0);
  const reading = useRef(false);
  const wanted = useRef<{ check: boolean } | null>(null);
  const gone = useRef(false);
  const read = async (check = false) => {
    wanted.current = { check: check || !!wanted.current?.check };
    if (reading.current) return;
    reading.current = true;
    while (wanted.current && !gone.current) {
      const ask = wanted.current;
      wanted.current = null;
      const at = changed.current;
      try {
        const res = await api.day.getDay({ project, date: props.date, check: ask.check });
        if (gone.current) break;
        if (at !== changed.current) {
          wanted.current ??= { check: false };
          continue;
        }
        keep(res.day);
        setError("");
      } catch (e) {
        if (!gone.current) setError(message(e));
      }
      if (!gone.current) setNow(Date.now());
    }
    reading.current = false;
  };

  // read with a host check on opening. After that the daemon reads the host
  // while the page is followed, and a Day row or a recorded change from the
  // stream reads the Day again with no check
  useEffect(() => {
    if (!project.trim()) return;
    void read(true);
    const again = () => {
      if (shown.current) void read(false);
    };
    const stops = [dayChanged.subscribe(again), boardChanged.subscribe(again)];
    const clock = setInterval(() => {
      const d = shown.current;
      setNow(Date.now());
      // past midnight the page is about another day
      if (d && !props.date && d.date !== dateIn(d.zone, Date.now())) void read(false);
    }, TICK_MS);
    return () => {
      gone.current = true;
      clearInterval(clock);
      for (const stop of stops) stop();
    };
  }, []);

  // whose move a task is follows its run, which moves with no Day row
  const moving = runsOf(day, project);
  const was = useRef<string | null>(null);
  useEffect(() => {
    if (was.current !== null && moving !== null && was.current !== moving) void read();
    was.current = moving;
  }, [moving]);

  // the tasks an id or a title typed into the add field could mean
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

  const date = day?.date ?? props.date;
  const saved = (d: Day | undefined) => {
    changed.current++;
    keep(d);
  };
  const change = async (task: string, value: DayChange) => saved((await api.day.editDay({ project, edit: { day: date, task, change: value } })).day);
  const move = async (task: string, reason: string, from: string, before: string, to = "") => {
    const res = await api.day.moveTask({ project, date, task, reason, startClock: from, endClock: before, to });
    saved(res.day);
    return res.to;
  };

  const mayChange = !!day?.editable && can(c, P.editDay);

  /** perform makes one change a project's template asked for, with this page's project and date. */
  const perform = mayChange
    ? async (call: DayCall) => {
        if (call.kind === "move") await move(call.task, call.reason, call.from, call.before, call.to);
        else await change(call.task, call.change);
      }
    : undefined;

  const actions: DayActions | undefined =
    day && mayChange
      ? {
          order: async (ids) => {
            const by = new Map(day.tasks.map((t) => [id(t), t]));
            // the finished tasks keep their place ahead of the ones reordered
            const tasks = [...day.tasks.filter(finished), ...ids.flatMap((i) => (by.get(i) ? [by.get(i)!] : []))];
            const drawn = { ...day, tasks, handOrder: true };
            setDay(drawn);
            try {
              await change("", { case: "order", value: { tasks: ids } });
            } catch (e) {
              // unless a newer Day came meanwhile
              if (shown.current === drawn) setDay(day);
              throw e;
            }
          },
          resetOrder: () => change("", { case: "order", value: { tasks: [] } }),
          must: (task, on) => change(task, { case: "must", value: on }),
          group: (task, name) => change(task, { case: "group", value: name }),
          note: (task, text) => change(task, { case: "note", value: text }),
          remove: (task, reason) => change(task, { case: "removed", value: reason }),
          add: (task) => change(task, { case: "added", value: { task } }),
          move: can(c, P.moveTask) ? move : undefined,
        }
      : undefined;

  const work: TaskWork | undefined = day?.editable
    ? {
        answer: can(c, P.listAsks) && can(c, P.answerAsk),
        finish: can(c, P.finish) && can(c, P.card),
        forward: can(c, P.forward) ? async (task, command) => (await api.runs.forward({ project, task, text: command })).note : undefined,
        start: can(c, P.start) ? (task) => api.runs.start({ project, token: task, mode: StartMode.SHIP }) : undefined,
        bundle: (lead) => bundleActions(project, lead, () => void read()),
      }
    : undefined;

  const template = props.builtin ? "" : templateOf(project, "day");
  const blocks = blocksOf(project, "day", DAY_BLOCKS, DAY_KNOWN);
  // the field that adds a task is part of the cards, which a template or a layout may leave out
  const adds = !!actions && blocks.includes("cards");
  const tools = day && (
    <div class="tools">
      {adds && <AddTask day={day} found={found} onFind={setQuery} add={actions!.add} />}
      <ViewOptions timeline={blocks.includes("timeline")} list={blocks.includes("cards")} />
    </div>
  );
  // a project's page that is drawn has no such field, and the search is then the candidates'
  useFind(adds ? () => document.querySelector<HTMLInputElement>(".f-day-add input") : undefined);

  const today = day ? dateIn(day.zone, now) : "";
  const isToday = !props.date || day?.date === today;
  const builtin = day && (
    <DayBody day={day} project={project} now={now} actions={actions} work={work} onFinished={() => void read(true)} blocks={blocks} />
  );
  const nav = day && [
    !isToday && (
      <a key="today" href={href("/day", { p: project })}>
        Back to today
      </a>
    ),
    day.earlier && (
      <a key="earlier" href={href("/day", { p: project, d: day.earlier })}>
        Earlier: {shortDate(day.earlier)}
      </a>
    ),
    day.later && (
      <a key="later" href={href("/day", { p: project, d: day.later })}>
        Later: {shortDate(day.later)}
      </a>
    ),
    template && (
      <a key="page" href={href("/day", { p: project, d: props.date, builtin: "1" })}>
        Built-in page
      </a>
    ),
    props.builtin && templateOf(project, "day") && (
      <a key="page" href={href("/day", { p: project, d: props.date })}>
        Project's page
      </a>
    ),
  ];

  return (
    <div class="f-day">
      <header class="f-day-head">
        <div class="words">
          <h1>{date ? longDate(date, today || date) : "Today"}</h1>
          {day && <p>{day.editable ? countLine(day.tasks) : "A past day. Nothing here can be changed."}</p>}
          {nav && nav.some(Boolean) && <nav aria-label="Other days">{nav}</nav>}
        </div>
        {!template && tools}
      </header>
      <SourceNotice />
      {day?.checkError && !failing(sourceOf("host")) && <Notice tone="warn">The host was not read: {day.checkError}</Notice>}
      {error && <Notice tone="bad">{error}</Notice>}
      {!props.date && <PickLine />}
      {!day && !error && <p class="f-muted">Loading…</p>}
      {day && template ? (
        <DayTemplate
          project={project}
          template={template}
          day={day}
          theme={dashboardOf(project)?.theme}
          read={fileReader(project)}
          perform={perform}
          // the page that stands in for a template of another version is the whole one
          builtin={
            <div class="f-day">
              {tools}
              {builtin}
            </div>
          }
          builtinHref={href("/day", { p: project, d: props.date, builtin: "1" })}
          link={props.link}
        />
      ) : (
        builtin
      )}
    </div>
  );
}
