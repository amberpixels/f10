import type { ComponentChildren } from "preact";
import { timestampDate, type Timestamp } from "@bufbuild/protobuf/wkt";
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";

import { CardActionKind } from "../../../gen/f10/v1/artifacts_pb";
import type { DayTask } from "../../../gen/f10/v1/day_pb";
import { StartMode } from "../../../gen/f10/v1/runs_pb";
import type { TaskRef } from "../../../gen/f10/v1/tasks_pb";
import { message, P, refusal, type Refusal } from "../api";
import { AskCard } from "../agents/AskCard";
import { AskCards } from "../agents/AskCards";
import { askKey } from "../agents/drafts";
import { blocksOf, dashboardOf, fileReader, layoutOf, templateOf } from "../custom/look";
import type { TemplateCall } from "../custom/actions";
import { NowTemplate, type Link } from "../custom/host";
import { anchor, backWord, finished, longDate, moved as reordered, planned, shortDate, taskId as id, windowLine } from "../day";
import { Button, IconButton, KeyLink } from "../kit/Button";
import { EmptyState } from "../kit/EmptyState";
import { Fold } from "../kit/Fold";
import { Notice } from "../kit/Notice";
import { Skeleton } from "../kit/Skeleton";
import { caller, can } from "../session";
import { useFind, useKeys } from "../shell/keys";
import { canOpen, openPanel } from "../shell/panels";
import { api, askProject, asksError, boardChanged, dayChanged, failing, hrefTo, keepProject, openAsks, ours, rememberRequests, rememberTitles, runs, sameProject, sourceOf } from "../store";
import { Bundle, type BundleActions } from "../task/Bundle";
import { TaskLink } from "../task/links";
import { asksYou } from "../task/move";
import { sideOf } from "../task/progress";
import { TaskList } from "../task/TaskList";
import { type Line, TaskRow } from "../task/TaskRow";
import { actionOf, type May, moveKey, nextOf } from "../now/action";
import { AddToNow } from "../now/AddTask";
import { DayBlocks } from "../now/DayBlocks";
import { DayFinish, offers } from "../now/DayFinish";
import { rowLines } from "../now/lines";
import { editNow, finishedWord, type Listing, type NowChange, type Off, offToday, putOff, readNow } from "../now/read";
import { MergeRail } from "../now/MergeRail";
import { isAbout, outsideAsks, useMoves, waiting } from "../now/moves";
import { NextTask, OldNote } from "../now/NextTask";
import { type Draft, TaskEdit } from "../now/TaskEdit";
import { JustFinished, NextUp, RunningApps } from "../now/ShortLists";
import "../now/now.css";
import { listView, timelineOf } from "../now/view";
import { ViewOptions } from "../now/ViewOptions";
import { bundleActions } from "./bundle";
import { SourceNotice } from "./common";
import { useFinish } from "./finish";
import { PickLine } from "./Pick";
import { fileHref, waitsOf } from "./Task";

/** The page's blocks as built in, and every block it can draw. moved is for a saved Day and a project with working days. */
export const NOW_BLOCKS = ["timeline", "cards", "moved", "candidates", "apps", "finished"];
/** left_out is the candidates' old name, which a project's layout may still use. */
export const NOW_KNOWN = [...NOW_BLOCKS, "left_out"];
/** The blocks that stand side by side. */
const SHORT = ["candidates", "apps", "finished"];

/** The shortest text the ledger is asked for a task to add, and how long typing must pause first. */
const FIND_MIN = 2;
const FIND_PAUSE_MS = 300;

/** How often the page's clock moves, for how long ago things were. */
const TICK_MS = 60_000;

/** How long a command that was sent stands in place of its key while nothing changes. */
const SENT_MS = 2 * 60_000;

/** How long a place the focus should go to is waited for. */
const FOCUS_MS = 1000;

/** What a person can change in Now. Each is one call, and rejects with why it was refused. */
export type NowActions = {
  order: (ids: string[]) => Promise<unknown>;
  /** resetOrder gives a hand order back to the facts. */
  resetOrder: () => Promise<unknown>;
  group: (task: string, name: string) => Promise<unknown>;
  note: (task: string, text: string) => Promise<unknown>;
  remove: (task: string, reason: string) => Promise<unknown>;
  add: (task: string) => Promise<unknown>;
  /** putOff takes the task off, to the top of the candidates, and answers when it is back. */
  putOff?: (task: string, off: Off) => Promise<{ backOn: string; dayNamed: boolean }>;
  /** must says the task is to be done today, unset with no calendar. */
  must?: (task: string, on: boolean) => Promise<unknown>;
};

/** What a person can do with the tasks themselves, each unset where they may not. */
export type TaskWork = {
  answer?: boolean;
  finish?: boolean;
  /** forward sends the task's agent a command, and answers what the delivery said beyond that. */
  forward?: (task: string, command: string) => Promise<string>;
  start?: (task: string) => Promise<unknown>;
  /** bundle is what the person can do to the bundle a task leads and to its sign-offs. */
  bundle?: (lead: string) => BundleActions | undefined;
};

/** countLine is whose move the open tasks are, in one sentence. more are the tasks that ask and are not in Now. */
export function countLine(tasks: DayTask[], more = 0): string {
  const open = tasks.filter((t) => !finished(t));
  if (open.length + more === 0) return "";
  const n = { you: more, agent: 0, wait: 0, none: 0 };
  for (const t of open) n[sideOf(t.progress, true)]++;
  const one = (k: number, single: string, many: string) => (k > 0 ? `${k} ${k === 1 ? single : many}` : "");
  const parts = [
    one(n.you, "needs you", "need you") || "Nothing needs you",
    one(n.agent, "is with an agent", "are with agents"),
    one(n.wait, "waits", "wait"),
    one(n.none, "has no known move", "have no known move"),
  ];
  return `${parts.filter(Boolean).join(", ")}.`;
}

/** A Pin keeps a task where it stood when something was opened on it, so a live update moves nothing under the pointer. */
type Pin = { task: DayTask; place: "ask" | "next" | "list" };

const pinnedTo = (pin: Pin | null, t: DayTask) => !!pin && id(pin.task) === id(t);

/**
 * ListingBody is Now below its title, or a saved Day. What is open, typed,
 * sent or refused is held here by task and not in a row, because a live update
 * draws rows anew. With no actions and no work it is read-only, as a saved Day is.
 */
export function ListingBody(props: {
  listing: Listing;
  project: string;
  now: number;
  actions?: NowActions;
  work?: TaskWork;
  /** onFinished runs once a finish went through, so Now is read again. */
  onFinished?: () => void;
  /** blocks are the blocks shown, in order, or the built-in ones when unset. */
  blocks?: string[];
  /** named says the project's layout names the timeline, which is else off until somebody turns it on. */
  named?: boolean;
}) {
  const { listing, project, now, actions, work } = props;
  const { groups, saved, calendar } = listing;
  const moved = useMoves(listing.tasks, project);
  const tasks = saved ? listing.tasks : moved;

  const [edit, setEdit] = useState<Pin | null>(null);
  const [draft, setDraft] = useState<Draft>({});
  // the field of the open edit that was saved last, until it changes again
  const [kept, setKept] = useState<"group" | "note">();
  const [finishPin, setFinishPin] = useState<Pin | null>(null);
  const [refused, setRefused] = useState<{ task: string; at: "act" | "edit"; error: Refusal } | null>(null);
  const [said, setSaid] = useState<{ text: ComponentChildren } | null>(null);
  // a command that was sent, until the task's move changes
  const [sent, setSent] = useState<Record<string, { key: string; word: string; at: number }>>({});
  // finished from this page, before Now says so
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
  const [, askDraw] = useState(0);
  const focusOn = (to: () => HTMLElement | null | undefined) => {
    focus.current = { to, until: Date.now() + FOCUS_MS };
    // only a draw takes the focus there, and the one for the change may be over already
    askDraw((n) => n + 1);
  };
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
  const moves = tasks.map(moveKey).join();
  useEffect(() => {
    setSent((s) => {
      const left = Object.entries(s).filter(([task, { key, at }]) => Date.now() - at < SENT_MS && tasks.some((t) => id(t) === task && moveKey(t) === key));
      return left.length === Object.keys(s).length ? s : Object.fromEntries(left);
    });
  }, [moves, now]);

  const looking = !!finishing && !!finishPin && id(finishPin.task) === finishing.task;
  // while a finish runs its task stays, whatever Now says of it meanwhile
  const open = tasks.flatMap((t) => {
    if (looking && pinnedTo(finishPin, t) && (finishing!.busy || !finished(t))) return [{ ...t, progress: finishPin!.task.progress, state: finishPin!.task.state }];
    if (finished(t)) return [];
    return [pinnedTo(edit, t) && planned(t) ? { ...t, progress: edit!.task.progress } : t];
  });
  const done = tasks.filter((t) => finished(t) && !open.some((o) => id(o) === id(t)));
  const order = tasks.filter((t) => !finished(t)).map(id);
  const names = (list: DayTask[]) => new Set(list.map((t) => id(t).toUpperCase()));

  const stands = (pin: Pin | null, place: Pin["place"]) => (pin?.place === place ? open.filter((t) => pinnedTo(pin, t)) : []);
  const pins = [looking ? finishPin : null, edit];
  const shown = [...new Set((props.blocks ?? NOW_BLOCKS).map((b) => (b === "left_out" ? "candidates" : b)))];
  const panels = !saved && shown.includes("cards");
  // the questions are read apart from Now. Until they are, the panels wait, or the task that asks would stand as the next one and then move
  const asks = panels ? waiting() : null;
  const early = panels && can(caller.value, P.listAsks) && !asks && !asksError.value;
  const ask = asks?.[0];
  const inList = pins.flatMap((p) => stands(p, "list"));
  const asker = ask && open.find((t) => isAbout(ask, t, project) && !pins.some((p) => p?.place !== "ask" && pinnedTo(p, t)));
  const next = !saved
    ? (pins.flatMap((p) => stands(p, "next"))[0] ??
      nextOf(open, [...inList, ...open.filter((t) => landed.includes(id(t)) || asks?.some((a) => isAbout(a, t, project)))]))
    : undefined;
  const rest = open.filter((t) => t !== next && t !== asker);

  const may: May = { answer: work?.answer, finish: work?.finish, forward: !!work?.forward, start: !!work?.start };
  const asked = (task: string) => {
    const t = tasks.find((d) => id(d) === task);
    return !!t && (openAsks.value ?? []).some((a) => isAbout(a, t, project));
  };
  // a task that is being edited is drawn with the move it had, and acted on with the one it has
  const fresh = (t: DayTask) => tasks.find((d) => id(d) === id(t)) ?? t;
  const actionFor = (t: DayTask) => (landed.includes(id(t)) ? undefined : actionOf(fresh(t), may, asked(id(t))));

  const place = (t: DayTask): Pin["place"] => (t === asker ? "ask" : t === next ? "next" : "list");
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
    setKept(undefined);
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

  const canMerge = !!merging && !byHand && !finishing && !early && shown.includes("cards");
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
          <KeyLink {...look} href={hrefTo(project, { page: "task", task })} data-key="act" aria-label={`Answer the question about ${task}`}>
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

  const putOffNow = (task: string, at: "act" | "edit", off: Off = { reason: "" }) => {
    let back = "";
    void call(task, "put off", at, async () => {
      back = backWord(await actions!.putOff!(task, off));
    }).then((taken) => {
      if (!taken) return;
      if (editing.current === task) setEdit(null);
      tell(task, back ? ` is put off to ${back}.` : " is put off. It leads the candidates.");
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
    void call("", "order", "edit", () => actions!.order(reordered(order, order.indexOf(task), by))).then(back);
  };

  // text that was changed again while it was being saved, by what it is of
  const later = useRef(new Map<string, string>());
  /** saveText saves a group or a note, the newest text last. What is typed stays until that very text is saved. */
  const saveText = async (task: string, what: "group" | "note", text: string): Promise<void> => {
    const key = `${what} ${task}`;
    if (calls.current.has(key)) return void later.current.set(key, text);
    const taken = await call(task, what, "edit", () => actions![what](task, text));
    if (taken && editing.current === task) {
      setDraft((d) => (d[what]?.trim() === text ? { ...d, [what]: undefined } : d));
      if (!later.current.has(key)) setKept(what);
    }
    const newer = later.current.get(key);
    later.current.delete(key);
    if (newer !== undefined && newer !== text) await saveText(task, what, newer);
  };

  const editOf = (t: DayTask) => {
    const task = id(t);
    if (!actions || !pinnedTo(edit, t) || !planned(t)) return undefined;
    return (
      <TaskEdit
        project={project}
        task={t}
        order={order}
        groups={groups}
        calendar={calendar}
        draft={draft}
        patch={(o) => {
          if (editing.current !== task) return;
          if (kept && kept in o) setKept(undefined);
          setDraft((d) => ({ ...d, ...o }));
        }}
        saved={kept}
        busy={(what) => busy(what, what === "order" ? "" : task)}
        refused={refusedOf(task, "edit") ?? refusedOf("", "edit")}
        onClose={() => closeEdit(task)}
        edits={{
          up: () => step(task, -1),
          down: () => step(task, 1),
          group: (name) => void saveText(task, "group", name),
          note: (text) => void saveText(task, "note", text),
          putOff: actions.putOff && ((off) => putOffNow(task, "edit", off)),
          must: actions.must && ((on) => void call(task, "must", "edit", () => actions.must!(task, on))),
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
  const why = (group: string) => groups.find((g) => g.name === group)?.reason;
  const lines = (t: DayTask, noted = false) => rowLines(t, { project, now, landed: landedIds, saved: !!saved, today: !!calendar, why, noted });
  const canEdit = (t: DayTask) => (actions && planned(t) && !landed.includes(id(t)) ? () => openEdit(t) : undefined);

  // what was refused or said of a task that is no longer there to say it under
  const lost =
    finishing?.error && !(looking && drawn(finishing.task))
      ? { task: finishing.task, error: finishing.error, close: finish.close }
      : refused && !(refused.at === "act" ? drawn(refused.task) : edit && (refused.task === "" || refused.task === id(edit.task)) && drawn(id(edit.task)))
        ? { task: refused.task, error: refused.error, close: () => setRefused(null) }
        : null;

  // the list takes copies marked as the reader's, and everything here the listing's own
  const rows = rest.map((t) => ({ ...t, mine: true }));
  const own = (t: { task?: { id: string } }) => rest.find((o) => id(o) === (t.task?.id ?? ""))!;

  // what the lists and the panels call once a task is started from Next up
  const startNext = async (task: string) => {
    setSaid(null);
    setRefused(null);
    await work!.start!(task);
    if (!actions) return tell(task, " is started.");
    // in Now it stays in sight, and from the candidates it is gone once it is started
    await actions.add(task).then(
      () => tell(task, " is started, and it is in Now."),
      (e) => tell(task, ` is started, but it was not added to Now: ${refusal(e).reason}`),
    );
  };

  const others = (asks?.length ?? 0) - 1;
  const askPanel = ask && (
    <div key={askKey(ask)} class="f-askpanel" id={asker && anchor(id(asker))} data-task={asker && id(asker)}>
      <AskCard ask={ask} end={asker && canEdit(asker) && <EditKey task={asker} open={pinnedTo(edit, asker)} onClick={canEdit(asker)!} />} />
      {asker && <Asker lines={lines(asker)}>{under(asker)}</Asker>}
      {others > 0 && (
        <p class="line">
          <a href={hrefTo(project, { page: "notifications" })}>{others === 1 ? "1 more question waits" : `${others} more questions wait`}</a>
        </p>
      )}
    </div>
  );
  const nextPanel = next && (
    <NextTask
      task={next}
      project={project}
      first={id(next) === listing.next}
      why={why(next.group)}
      lines={lines(next, true)}
      action={keyFor(next)}
      later={
        actions?.putOff &&
        !landed.includes(id(next)) &&
        !(looking && finishing!.task === id(next)) && (
          <Button kind="quiet" size="large" busy={busy("put off", id(next))} onClick={() => putOffNow(id(next), "act")}>
            {calendar ? "Next working day" : "Put off"}
          </Button>
        )
      }
      onEdit={canEdit(next)}
      editing={pinnedTo(edit, next)}
    >
      {under(next)}
    </NextTask>
  );
  const row = early ? <Skeleton of="panel" /> : (askPanel || nextPanel) && (
    <div class="f-panels">
      {askPanel}
      {nextPanel}
    </div>
  );

  const view = timelineOf(!!props.named);
  // a page with no list of them leads to the page that has one
  const finishedHref = saved || shown.includes("finished") ? undefined : hrefTo(project, { page: "finished" });
  const parts: Record<string, ComponentChildren> = {
    timeline:
      view === "blocks" ? (
        <DayBlocks key="blocks" listing={{ ...listing, tasks }} project={project} finishedHref={finishedHref} />
      ) : (
        view === "line" && <MergeRail key="line" listing={{ ...listing, tasks }} project={project} finishedHref={finishedHref} />
      ),
    cards: (
      <div key="cards" class="f-now-tasks" data-block="cards">
        <Nothing listing={listing} startable={shown.includes("candidates") && !!work?.start && listing.nextUp.length > 0} project={project} />
        {(rest.length > 0 || (actions && listing.handOrder)) && (
          <section id="now-cards">
            {rest.length > 0 && <h2 class="part">{saved ? "This day's tasks" : "Now"}</h2>}
            {actions && listing.handOrder && (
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
        {saved && done.length > 0 && (
          <Fold id="now-finished" summary={`${listing.finishedCount} ${finishedWord(listing)}`}>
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
    moved: calendar ? (
      <OffToday key="moved" listing={listing} project={project} />
    ) : !!saved?.moved.length && (
      <section key="moved" data-block="moved">
        <h2 class="part">Moved off this day</h2>
        <ul class="f-tasks">
          {saved.moved.map((m) => {
            const when = windowLine(m.window, 0).text;
            return (
              m.task && (
                <li key={m.task.id} class="f-row">
                  <TaskLink task={m.task} project={project}>
                    <span class="f-muted">
                      To{" "}
                      <a class="f-ref" href={hrefTo(project, { page: "finished", date: m.to })}>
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
  };
  const short: Record<string, ComponentChildren> = {
    candidates: <NextUp key="candidates" tasks={listing.nextUp} project={project} start={work?.start && startNext} />,
    apps: <RunningApps key="apps" project={project} />,
    finished: <JustFinished key="finished" tasks={done} project={project} />,
  };
  // neighbouring short lists stand in one row
  const blocks: ComponentChildren[] = [];
  for (let i = 0; i < shown.length; i++) {
    if (!SHORT.includes(shown[i])) {
      blocks.push(parts[shown[i]]);
      continue;
    }
    const from = i;
    while (SHORT.includes(shown[i + 1])) i++;
    if (saved) continue;
    blocks.push(
      <div key={shown[from]} class="f-shorts">
        {shown.slice(from, i + 1).map((b) => short[b])}
      </div>,
    );
  }

  return (
    <div class="f-now">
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
      {panels && can(caller.value, P.listAsks) ? (
        <AskCards of={(a) => ours(askProject(a))} shown={ask ? [ask] : []}>
          {row || <></>}
        </AskCards>
      ) : (
        panels && row
      )}
      {!shown.includes("cards") && <Nothing listing={listing} startable={false} project={project} />}
      {listing.many && (
        <p class="line f-muted" data-many>
          {order.length} tasks are open, and Now is meant for a few. Put off what is not next.
        </p>
      )}
      {listing.teammates.length > 0 && (
        <p class="line f-muted" data-teammates>
          Left out, planned earlier but a teammate's:{" "}
          {listing.teammates.map((t, i) => (
            <span key={t.task?.id}>
              {i > 0 && "; "}
              {t.task && <TaskLink task={t.task} project={project} inline />}, {t.who}
            </span>
          ))}
        </p>
      )}
      {blocks}
    </div>
  );
}

/** OffToday is what was put off in this working day, and when each task is back. */
function OffToday({ listing, project }: { listing: Listing; project: string }) {
  const off = offToday(listing);
  if (off.length === 0) return null;
  return (
    <section data-block="moved">
      <h2 class="part">Put off today</h2>
      <ul class="f-tasks">
        {off.map((h) => {
          const when = windowLine(h.window, 0).text;
          const back = backWord(h);
          return (
            h.task && (
              <li key={h.task.id} class="f-row">
                <TaskLink task={h.task} project={project}>
                  <span class="f-muted">{[`${back ? `To ${back}` : "To the candidates"}${h.reason && `: ${h.reason}`}`, when].filter(Boolean).join(". ")}</span>
                </TaskLink>
              </li>
            )
          );
        })}
      </ul>
    </section>
  );
}

/** EditKey opens the edit of a task whose panel is a question. */
function EditKey({ task, open, onClick }: { task: DayTask; open: boolean; onClick: () => void }) {
  return <IconButton icon="more" label={`Edit ${task.task?.title || id(task)}`} aria-expanded={open} data-key="edit" onClick={onClick} />;
}

/** Asker is what the task that asks says beside its question, and what is open on it. */
function Asker({ lines, children }: { lines: Line[]; children?: ComponentChildren }) {
  if (lines.length === 0 && !children) return null;
  return (
    <div class="more">
      {lines.length > 0 && (
        <span class="lines">
          {lines.map((l, i) => (
            <span key={i} class={l.tone === "text" ? undefined : `f-${l.tone ?? "muted"}`}>
              {l.text}
            </span>
          ))}
        </span>
      )}
      {children}
    </div>
  );
}

/** Nothing says why no task is open, and what to do next. startable says that Next up has a task to start. */
function Nothing({ listing: l, startable, project }: { listing: Listing; startable: boolean; project: string }) {
  if (l.saved) {
    if (l.tasks.length === 0) return <EmptyState title={l.saved.saved ? "Nothing was planned for this day" : "No plan was saved for this day"} />;
    if (!l.saved.saved) return <p class="line f-muted">No plan was saved for this day. These tasks were moved to it.</p>;
    return l.tasks.every(finished) ? <EmptyState title="Everything planned for this day is merged" /> : null;
  }
  if (l.tasks.some((t) => !finished(t))) return null;
  const make = canOpen("new");
  const tasks = can(caller.value, P.candidates) && <a href={hrefTo(project, { page: "tasks" })}>Tasks</a>;
  return (
    <EmptyState
      title={l.tasks.length === 0 ? "Nothing is on the table" : `Everything on the table is ${finishedWord(l)}`}
      action={make && <Button onClick={() => openPanel("new")}>New task</Button>}
    >
      {startable ? (
        <p>Start one of the tasks in Next up{make && ", or make a new one"}.</p>
      ) : (
        (tasks || make) && (
          <p>
            {tasks ? <>Pick one from {tasks}</> : "Make a new one"}
            {tasks && make && ", or make a new one"}.
          </p>
        )
      )}
    </EmptyState>
  );
}

/** remember keeps a listing's titles for the pages that hold an id alone. */
export function remember(proj: string, d: Listing) {
  rememberRequests(d.tasks.flatMap((t) => [t.pr, ...t.members.map((m) => m.pr)]));
  rememberTitles(
    proj,
    [...d.tasks.flatMap((t) => (t.task ? [t.task, ...t.after] : t.after)), ...d.teammates.flatMap((t) => (t.task ? [t.task] : [])), ...d.candidates.flatMap((c) => (c.task ? [c.task] : []))],
  );
}

/** runsOf changes when a run of one of Now's tasks starts, moves on, asks or stops. It is null before the runs are read. */
function runsOf(listing: Listing | null, project: string): string | null {
  if (!listing || !runs.value) return null;
  const tasks = new Set(listing.tasks.flatMap((t) => [t, ...t.members]).map((t) => t.task?.id.toUpperCase()));
  return JSON.stringify(
    runs.value.flatMap(({ run: r }) =>
      r && tasks.has(r.task.toUpperCase()) && sameProject(r.root, project) ? [[r.task, r.capture, r.plan, r.ship, r.leaf, r.ask !== ""]] : [],
    ),
  );
}

/** NowView is the page of Now. link stands in for the frame's channel under test. */
export function NowView(props: { project: string; builtin?: boolean; link?: Link }) {
  const { project } = props;
  const [listing, setListing] = useState<Listing | null>(null);
  const [error, setError] = useState("");
  const [now, setNow] = useState(Date.now());
  const [found, setFound] = useState<TaskRef[]>([]);
  const c = caller.value;
  const shown = useRef<Listing | null>(null);
  shown.current = listing;

  const keep = (l: Listing | undefined) => {
    if (!l) return;
    remember(project, l);
    setListing(l);
  };

  // A read can take seconds. One runs at a time, with one more after it for
  // whatever moved meanwhile, and one that a change overtook is read again:
  // it is from before the change.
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
        const read = await readNow(project, ask.check);
        if (gone.current) break;
        if (at !== changed.current) {
          wanted.current ??= { check: false };
          continue;
        }
        keep(read);
        keepProject(project);
        setError("");
      } catch (e) {
        if (!gone.current) setError(message(e));
      }
      if (!gone.current) setNow(Date.now());
    }
    reading.current = false;
  };

  // read with a host check on opening. After that the daemon reads the host
  // while the page is followed, and a row of Now or a recorded change from the
  // stream reads it again with no check
  useEffect(() => {
    if (!project.trim()) return;
    void read(true);
    const again = () => {
      if (shown.current) void read(false);
    };
    const stops = [dayChanged.subscribe(again), boardChanged.subscribe(again)];
    const clock = setInterval(() => {
      setNow(Date.now());
      // the next working day started, or a task put off is back
      const at = shown.current?.calendar?.changesAt;
      if (at && timestampDate(at).getTime() <= Date.now()) void read(false);
    }, TICK_MS);
    return () => {
      gone.current = true;
      clearInterval(clock);
      for (const stop of stops) stop();
    };
  }, []);

  // whose move a task is follows its run, which moves with no row of Now
  const moving = runsOf(listing, project);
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

  const saved = (l: Listing | undefined) => {
    changed.current++;
    keep(l);
  };
  const change = async (task: string, value: NowChange) => saved(await editNow(project, task, value));
  const off = async (task: string, how: Off) => {
    const res = await putOff(project, task, how);
    saved(res.listing);
    return res;
  };

  const mayChange = !!listing && can(c, P.editNow);

  /** perform makes one change a project's template asked for, with this page's project. */
  const perform = mayChange
    ? async (call: TemplateCall) => {
        if (call.kind === "putOff") await off(call.task, call);
        else await change(call.task, call.change);
      }
    : undefined;

  const actions: NowActions | undefined =
    listing && mayChange
      ? {
          order: async (ids) => {
            const by = new Map(listing.tasks.map((t) => [id(t), t]));
            // the finished tasks keep their place ahead of the ones reordered
            const tasks = [...listing.tasks.filter(finished), ...ids.flatMap((i) => (by.get(i) ? [by.get(i)!] : []))];
            const drawn = { ...listing, tasks, handOrder: true };
            setListing(drawn);
            try {
              await change("", { case: "order", value: { tasks: ids } });
            } catch (e) {
              // unless a newer one came meanwhile
              if (shown.current === drawn) setListing(listing);
              throw e;
            }
          },
          resetOrder: () => change("", { case: "order", value: { tasks: [] } }),
          group: (task, name) => change(task, { case: "group", value: name }),
          note: (task, text) => change(task, { case: "note", value: text }),
          remove: (task, reason) => change(task, { case: "removed", value: reason }),
          add: (task) => change(task, { case: "added", value: { task } }),
          putOff: can(c, P.putOff) ? off : undefined,
          must: listing.calendar && ((task, on) => change(task, { case: "must", value: on })),
        }
      : undefined;

  const work: TaskWork | undefined = listing
    ? {
        answer: can(c, P.listAsks) && can(c, P.answerAsk),
        finish: can(c, P.finish) && can(c, P.card),
        forward: can(c, P.forward) ? async (task, command) => (await api.runs.forward({ project, task, text: command })).note : undefined,
        start: can(c, P.start) ? (task) => api.runs.start({ project, token: task, mode: StartMode.SHIP }) : undefined,
        bundle: (lead) => bundleActions(project, lead, () => void read()),
      }
    : undefined;

  const template = props.builtin ? "" : templateOf(project, "now");
  const blocks = blocksOf(project, "now", NOW_BLOCKS, NOW_KNOWN);
  const named = !!layoutOf(project, "now")?.includes("timeline");
  const [adding, setAdding] = useState(false);
  const adder = useRef<HTMLDivElement>(null);
  // the field that adds a task is part of the cards, which a template or a layout may leave out
  const adds = !!actions && blocks.includes("cards");
  const tools = listing && (
    <div class="tools">
      {adds && <AddToNow listing={listing} found={found} onFind={setQuery} add={actions!.add} open={adding} onOpenChange={setAdding} keyRef={adder} />}
      <ViewOptions timeline={blocks.includes("timeline")} list={blocks.includes("cards")} named={named} />
    </div>
  );
  // a project's page that is drawn has no such field, and the search is then the candidates'
  // the search needs a place for the focus at once. The field comes with the popover, which then takes the focus from its key
  const openAdd = () => {
    setAdding(true);
    return adder.current?.querySelector<HTMLElement>("input, button") ?? null;
  };
  useFind(adds ? openAdd : undefined);

  const builtin = listing && (
    <ListingBody listing={listing} project={project} now={now} actions={actions} work={work} onFinished={() => void read(true)} blocks={blocks} named={named} />
  );
  // nothing reads Now again when a source only recovers, so the listing's
  // error stands until the host answered later than the listing knows of
  const host = sourceOf("host");
  const answered = (t?: Timestamp) => (t ? timestampDate(t).getTime() : 0);
  const recovered = answered(host?.answeredAt) > answered(listing?.checkedAt);
  const checkError = failing(host) ? host!.error : recovered ? "" : (listing?.checkError ?? "");
  const current = useMemo(() => listing && { ...listing, checkError }, [listing, checkError]);

  const moves = useMoves(listing?.tasks ?? [], project);
  // Just finished has the same link
  const justFinished = !template && blocks.includes("finished") && moves.some(finished);
  const nav = [
    can(c, P.finished) && !justFinished && (
      <a key="finished" href={hrefTo(project, { page: "finished" })}>
        What was finished
      </a>
    ),
    template && (
      <a key="page" href={hrefTo(project, { page: "home" }, { builtin: "1" })}>
        Built-in page
      </a>
    ),
    props.builtin && templateOf(project, "now") && (
      <a key="page" href={hrefTo(project, { page: "home" })}>
        Project's page
      </a>
    ),
  ].filter(Boolean);

  return (
    <div class="f-now">
      <header class="f-now-head">
        <div class="words">
          {/* it takes the focus when the last question is gone */}
          <h1 tabIndex={-1}>Home</h1>
          {listing?.calendar && (
            <p data-date>
              {longDate(listing.calendar.date)}
              {!listing.calendar.working && ". Not a working day"}
            </p>
          )}
          {listing ? <p>{countLine(moves, outsideAsks(waiting(), moves, project))}</p> : !error && <Skeleton of="line" quiet />}
          {nav.length > 0 && <nav aria-label="More of Home">{nav}</nav>}
        </div>
        {!template && tools}
      </header>
      <SourceNotice />
      {!failing(host) && checkError && (
        <Notice tone="warn">
          The host was not read: {checkError.replace(/\.$/, "")}. {host ? "It is read again by itself." : "Reload the page later to read it again."}
        </Notice>
      )}
      {error && <Notice tone="bad">Now was not read: {error}</Notice>}
      <PickLine />
      {!listing && !error && (
        <>
          <Skeleton of="panel" />
          <Skeleton of="tasks" head quiet />
        </>
      )}
      {current && template ? (
        <NowTemplate
          project={project}
          template={template}
          listing={current}
          now={now}
          theme={dashboardOf(project)?.theme}
          read={fileReader(project)}
          perform={perform}
          // the page that stands in for a template of another version is the whole one
          builtin={
            <div class="f-now">
              {tools}
              {builtin}
            </div>
          }
          builtinHref={hrefTo(project, { page: "home" }, { builtin: "1" })}
          link={props.link}
        />
      ) : (
        builtin
      )}
    </div>
  );
}
