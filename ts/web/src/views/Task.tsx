import { create } from "@bufbuild/protobuf";
import type { ComponentChildren } from "preact";
import { useEffect, useRef, useState } from "preact/hooks";

import type { Ask } from "../../../gen/agents/v1/asks_pb";
import { type Artifact, type TaskCard, TaskCardSchema } from "../../../gen/f10/v1/artifacts_pb";
import { type DayTask, DayTaskState } from "../../../gen/f10/v1/day_pb";
import { type Run, type RunStatus, StartMode, type Subtask } from "../../../gen/f10/v1/runs_pb";
import type { TaskRef, Task as TrackerTask } from "../../../gen/f10/v1/tasks_pb";
import { useAction } from "../action";
import { AnsweredRows } from "../agents/AnsweredRows";
import { AskCards } from "../agents/AskCards";
import { askKey } from "../agents/drafts";
import { Flow } from "../agents/Flow";
import { flowOf, HELD } from "../agents/words";
import { message, P } from "../api";
import { sizeText, taskId } from "../day";
import { sizeOf, sizeWords } from "../now/order";
import { readNow } from "../now/read";
import { ago, phaseWord } from "../format";
import { Button } from "../kit/Button";
import { Checkbox } from "../kit/Checkbox";
import { Facts } from "../kit/Facts";
import { Field } from "../kit/Field";
import { Fold } from "../kit/Fold";
import { Notice } from "../kit/Notice";
import { Skeleton } from "../kit/Skeleton";
import { ExplainLinks } from "../records/ExplainLinks";
import { ExplainKey, ExplainTask, mayExplain } from "../records/start";
import { noteOpened } from "../opened";
import { cameFrom } from "../router";
import { addressOf, up } from "../servers";
import { caller, can } from "../session";
import { wayBack } from "../shell/pages";
import { useSurface } from "../shell/surface";
import { startReply } from "../shell/start";
import { api, askProject, boardChanged, dayChanged, hrefTo, openAsks, ours, refreshAsks, rememberRequests, rememberTitles, runs } from "../store";
import { Bundle } from "../task/Bundle";
import { Document, LinkedText } from "../task/Document";
import { FileList } from "../task/FileList";
import { Findings } from "../task/Findings";
import { CheckList } from "../task/FinishPanel";
import { plainAddress, requestNumber, trackerOf, webAddress } from "../task/address";
import { PrLink, type PrLike, prNumber, TaskLink } from "../task/links";
import { MessageBox } from "../task/MessageBox";
import { NoteText } from "../task/NoteText";
import { asksYou, waitsInPane } from "../task/move";
import { type MoveCalls, MovePanel } from "../task/MovePanel";
import { cap } from "../task/progress";
import { SignOff } from "../task/SignOff";
import { TaskHeader } from "../task/TaskHeader";
import { TaskRow } from "../task/TaskRow";
import "../task/taskpage.css";
import { Verdicts } from "../task/Verdict";
import { useUnsent } from "../unsent";
import { bundleActions } from "./bundle";
import { SourceNotice } from "./common";
import { useRun } from "./runRead";
import { CardServices } from "./Servers";

/** fileHref opens one of a task's files in the client: a demo report on its own page. */
export function fileHref(project: string, task: string, a: Artifact): string | undefined {
  if (a.kindName === "demo") return hrefTo(project, { page: "demo", task });
  return hrefTo(project, { page: "file", task, kind: a.kindName, name: a.name });
}

/** asksOf picks the asks about task among those this tab's inbox lists. Two projects may each have a task of that id. */
const asksOf = (task: string) => (a: Ask) => a.labels.task?.toLowerCase() === task.toLowerCase() && ours(askProject(a));

/** waitsOf is what must land before the task: the one it builds on first, and each once. */
export function waitsOf(card?: TaskCard | null) {
  if (!card) return [];
  return [...(card.after ? [card.after] : []), ...card.blockedBy.filter((b) => b.id !== card.after?.id)];
}

export function Part({ title, children }: { title: string; children: ComponentChildren }) {
  return (
    <section class="part">
      <h2>{title}</h2>
      {children}
    </section>
  );
}

/**
 * PartTick declares the task's open request part one: the merge then leaves
 * the task open, and its progress says what is left. Unticking takes it back.
 */
export function PartTick(props: { card: TaskCard; project: string; task: string; done: () => void }) {
  const onCard = !!props.card.progress?.declared;
  // the card is read again from a board saved before the write, so the
  // answer stands until the card's own word agrees with it
  const [answered, setAnswered] = useState<boolean | null>(null);
  const declared = answered ?? onCard;
  const [left, setLeft] = useState(props.card.progress?.left ?? "");
  const a = useAction();

  useEffect(() => {
    if (answered === onCard) setAnswered(null);
  }, [answered, onCard]);

  const send = (undo: boolean) =>
    a.run(async () => {
      await api.runs.declarePart({ project: props.project, task: props.task, undo, left: undo ? "" : left.trim() });
      setAnswered(!undo);
      props.done();
      return "";
    });

  return (
    <div class="part-one">
      <Checkbox
        label="This PR is part one"
        hint="The task stays open after it merges."
        checked={declared}
        disabled={a.busy}
        onChange={() => void send(declared)}
      />
      {!declared && <Field label="What is left, in one line (optional)" name="left" value={left} disabled={a.busy} onInput={setLeft} />}
      {a.error && (
        <Notice tone="bad" fix={a.error.fix}>
          {a.error.reason}
        </Notice>
      )}
    </div>
  );
}

/** Subtasks are a parent's own tasks, a row each. One with no move to tell says where it stands in words. */
function Subtasks({ subtasks, project }: { subtasks: Subtask[]; project: string }) {
  return (
    <ul class="f-tasks">
      {subtasks.map((s) => {
        const told = !!s.progress?.mover || s.progress?.step === "done";
        const at = told ? "" : [s.stage, s.step].filter(Boolean).join(", ");
        return (
          <TaskRow
            key={s.id}
            item={{ task: s, progress: s.progress, pr: s.pr ? { url: s.pr, state: s.prState, checks: s.checks, heldBy: s.prHeldBy, landedOn: s.prLandedOn } : undefined }}
            project={project}
            lines={at ? [{ text: cap(at) }] : []}
          />
        );
      })}
    </ul>
  );
}

/** RunFlow is the steps of the task's run, folded: the panel says already where it stands. */
function RunFlow({ status, asking }: { status: RunStatus; asking: boolean }) {
  const steps = flowOf(status, asking);
  if (steps.length === 0) return null;
  const at = steps.findIndex((s) => s.kind === "now");
  return (
    <Fold summary={at < 0 ? `The flow: ${steps.length} steps` : `The flow: step ${at + 1} of ${steps.length}, ${steps[at].name}`}>
      <Flow steps={steps} />
    </Fold>
  );
}

/** hasFiles says a file is kept for the task. */
export const hasFiles = (card?: TaskCard | null) => !!card?.files.length;

/** serversOf is the addresses of the task's servers that are up, each once. */
export const serversOf = (card?: TaskCard | null) => {
  const urls = [...(card?.services ?? []).filter((s) => s.task && up(s)), ...(card?.outside ?? [])].map((s) => addressOf(s.url));
  return [...new Set(urls.filter(Boolean))];
};

/** requestOf is the task's request, with the run's own read of it where one is newer than the saved board. */
function requestOf(card?: TaskCard | null, status?: RunStatus | null): PrLike | undefined {
  const pr = card?.pr;
  const s = status?.shipment;
  if (!s?.pr) return pr;
  const state = s.prState.toLowerCase() || pr?.state;
  const own = !pr || !pr.url || pr.url === s.pr;
  // where a merged one stands is the board's word, which the run's own read does not have
  const stands = own && { heldBy: pr?.heldBy, landedOn: pr?.landedOn };
  return { number: own ? pr?.number : undefined, url: s.pr, state, draft: own && pr?.draft, checks: s.checks?.state || (own ? pr?.checks : ""), ...stands };
}

/** requestFacts is what the request still says beside its link: who looked at it, and what keeps it from merging. */
function requestFacts(card: TaskCard): string {
  const { pr, review } = card;
  const facts = [
    review?.approvals && `${review.approvals} approved`,
    review?.changesRequested && `${review.changesRequested} asked for changes`,
    review?.open && `${review.open} ${review.open === 1 ? "finding" : "findings"} open`,
    review?.asks && `${review.asks} ask you`,
    review?.remoteOpen && "a remote review waits for an answer",
    pr?.mergeable && pr.mergeable !== "clean" && pr.mergeable,
    pr?.text && `description ${pr.text}`,
  ];
  return cap(facts.filter(Boolean).join(", "));
}

/** runLine is what the run is at: "Ship running, at review, 3m ago". */
function runLine(r: Run): string {
  const phase = { capture: r.capture, plan: r.plan, ship: r.ship }[r.skill];
  return [cap([r.skill, phase !== undefined && phaseWord(phase)].filter(Boolean).join(" ")), r.leaf && `at ${r.leaf}`, ago(r.updated)]
    .filter(Boolean)
    .join(", ");
}

/** A place is where the task stands in Now. */
type Place = { task: DayTask; at: number; of: number };

/** placeIn is the task's place among Now's open tasks, 0 for one that is finished there. */
function placeIn(tasks: DayTask[], id: string): Place | null {
  const task = tasks.find((t) => t.task?.id.toLowerCase() === id.toLowerCase());
  const open = tasks.filter((t) => t.state !== DayTaskState.FINISHED);
  return task ? { task, at: open.indexOf(task) + 1, of: open.length } : null;
}

/** Details is the task's facts. readOnly leaves out the keys that explain an earlier request, for a place that starts nothing. waits are what must land first, where nothing else names them. */
export function Details(props: { card: TaskCard | null; status?: RunStatus | null; place?: Place | null; project: string; readOnly?: boolean; waits?: TaskRef[] }) {
  const { card, status, place, project, readOnly, waits = [] } = props;
  const p = card?.progress;
  const day = place?.task;
  const failed = status?.shipment?.checks?.failed ?? [];
  // the open request has no key of its own: the task's explain reads the same change
  const links = (prs: PrLike[]) =>
    prs.map((r) => (
      <span key={r.url || r.number} class="f-explain-key">
        <PrLink pr={r} />
        {!readOnly && prNumber(r) > 0 && (
          <ExplainKey project={project} subject={{ case: "request", value: prNumber(r) }} label="Explain" name={`PR #${prNumber(r)}`} quiet />
        )}
      </span>
    ));
  return (
    <Facts
      rows={[
        ["Stage", !p && card?.stage && cap(card.stage)],
        ["Request", card && requestFacts(card)],
        ["Failed checks", failed.length > 0 && <CheckList checks={failed} failed />],
        ["Merged before", !!p?.parts.length && links(p.parts)],
        ["Left after", p?.left && <LinkedText text={p.left} />],
        ["Earlier", !!card?.earlierPrs.length && links(card.earlierPrs)],
        [
          "Depends on",
          waits.length > 0 &&
            waits.map((t, i) => (
              <span key={t.id}>
                {i > 0 && ", "}
                <TaskLink task={t} project={project} inline />
              </span>
            )),
        ],
        ["Ships with", card?.inBundle && <TaskLink task={card.inBundle} project={project} inline />],
        ["Now", place && place.at > 0 && `${place.at} of ${place.of}`],
        ["Size", card && sizeWords(sizeOf(card))],
        ["Changes", day && sizeText(day.additions, day.deletions) && `${sizeText(day.additions, day.deletions)} lines`],
        ["Note", day && !day.noteOutdated && day.note && <NoteText text={day.note} project={project} own={taskId(day)} addresses />],
        ["Run", status?.run && runLine(status.run)],
        ["Read", card?.boardAt && ago(card.boardAt)],
      ]}
    />
  );
}

/** TaskText is the task as its tracker holds it. It starts open where nothing else is written yet. */
export function TaskText({ read, open, again }: { read: TrackerRead; open: boolean; again: () => void }) {
  const [start] = useState(open);
  if (read.error)
    return (
      <Notice tone="bad" action={<Button onClick={again}>Try again</Button>}>
        The task's text was not read: {read.error}
      </Notice>
    );
  const text = read.task?.text ?? "";
  if (!text.trim()) return null;
  return (
    <Fold summary="The task's text" open={start}>
      <Document text={text} />
    </Fold>
  );
}

type TrackerRead = { task: TrackerTask | null; error: string };

/** A state in capitals is a host's own word for it, and reads as one of the page's. */
const stateWord = (state: string) => (state === state.toUpperCase() ? cap(state.toLowerCase()) : state);

/**
 * TrackerFacts is what the tracker holds on the task beside its text. It
 * stands under the tracker's name, because its status can differ from f10's
 * step and a field can be named as one of f10's facts. Until the tracker
 * has answered, the card says what was last saved of it. shown is the
 * addresses in the page's header.
 */
export function TrackerFacts({ task, card, url, shown }: { task?: TrackerTask | null; card?: TaskCard | null; url: string; shown: string[] }) {
  const said = new Set(shown.filter(Boolean).map(sameAs));
  const priority = (task ? task.priority : card?.priority) ?? "";
  const rows: [string, ComponentChildren][] = [
    ["Status", stateWord(task ? task.status || task.state : (card?.status ?? ""))],
    ["Priority", cap(priority)],
    ["Labels", task?.labels.join(", ")],
    ...(task?.properties ?? []).filter((p) => !said.has(sameAs(p.value.trim())) && !(priority && p.name.toLowerCase() === "priority")).map((p): [string, ComponentChildren] => [p.name, p.value && <LinkedText text={p.value} />]),
  ];
  if (!rows.some(([, v]) => v)) return null;
  return (
    <Part title={`In ${webAddress(url) ? trackerOf(url).site : "the tracker"}`}>
      <Facts rows={rows} />
    </Part>
  );
}

/** sameAs is an address to compare: a request's pages, such as its files, are all the request. */
const sameAs = (url: string) => {
  const n = requestNumber(url);
  return n ? plainAddress(url).replace(new RegExp(`(/(?:pull|merge_requests)/${n}).*`), "$1") : plainAddress(url);
};

/**
 * useTaskRead reads a task: its card, and its text from the tracker. A task's
 * page and its short version both draw from it. acted asks for all of it again.
 */
export function useTaskRead(root: string, task: string, acted = 0) {
  const c = caller.value;
  const [got, setGot] = useState<{ card: TaskCard | null; error: string } | null>(null);
  const [tracker, setTracker] = useState<TrackerRead | null>(null);

  // a task that is only mentioned was not opened
  const { over } = useSurface();
  const noted = useRef(false);

  // the run list moves with live events; the task's own read follows it
  const tick = runs.value;
  // so does what moved with no run, such as an agent that waits in its terminal
  const moves = boardChanged.value;
  // a question that closed with no run moving is no longer the task's move
  const asked = (openAsks.value ?? []).filter(asksOf(task)).map(askKey).join("\n");

  useEffect(() => {
    if (!can(c, P.card)) return;
    let gone = false;
    (async () => {
      try {
        const card = (await api.artifacts.getTaskCard({ project: root, task })).card ?? null;
        if (gone) return;
        if (!over && card?.task?.title && can(c, P.findTasks)) {
          // once a visit, or a page in the background would keep moving its task to the front
          noteOpened(root, card.task, !noted.current);
          noted.current = true;
        }
        if (card) {
          rememberRequests([card.pr, ...card.earlierPrs, ...(card.progress?.parts ?? []), ...(card.bundle?.members ?? []).map((m) => m.pr)]);
          rememberTitles(
            root,
            [card.task, card.after, card.inBundle, ...card.blockedBy, ...(card.bundle?.members ?? []).map((m) => m.task)].flatMap(
              (t) => (t ? [t] : []),
            ),
          );
        }
        setGot({ card, error: "" });
      } catch (e) {
        if (!gone) setGot((was) => ({ card: was?.card ?? null, error: message(e) }));
      }
    })();
    return () => {
      gone = true;
    };
  }, [tick, acted, asked, moves]);

  // The tracker is asked once a visit, and again once the task has moved: a
  // live event must not cost a call that leaves the machine.
  const step = got?.card?.progress?.step ?? "";
  const seen = useRef("");
  const [moved, setMoved] = useState(0);
  useEffect(() => {
    if (step && seen.current && step !== seen.current) setMoved((n) => n + 1);
    if (step) seen.current = step;
  }, [step]);

  useEffect(() => {
    if (!can(c, P.readTask)) return;
    let gone = false;
    api.tasks
      .getTask({ project: root, id: task, skipImages: true })
      .then((res) => {
        if (gone) return;
        if (res.task?.ref) rememberTitles(root, [res.task.ref]);
        setTracker({ task: res.task ?? null, error: "" });
      })
      .catch((e) => {
        // a text already on the page stays: the task did not lose it
        if (!gone) setTracker((was) => (was?.task ? was : { task: null, error: message(e) }));
      });
    return () => {
      gone = true;
    };
  }, [acted, moved]);

  return { got, tracker };
}

/** TaskView is a task's page. Another task starts it afresh, so nothing read for one is shown for the next. */
export function TaskView(props: { root: string; task: string }) {
  return <TaskPage key={`${props.root}\n${props.task}`} {...props} />;
}

function TaskPage({ root, task }: { root: string; task: string }) {
  const c = caller.value;
  // what is typed to the agent, until it is taken
  const [note, setNote] = useState("");
  useUnsent(!!note.trim());
  const [place, setPlace] = useState<Place | null>(null);

  // an action on the card moves the stage, so all of it is read again after one
  const [acted, setActed] = useState(0);
  const changed = () => setActed((n) => n + 1);
  const { got, tracker } = useTaskRead(root, task, acted);

  const read = useRun(root, task, acted);
  const card = got?.card ?? null;

  const day = dayChanged.value;
  useEffect(() => {
    if (!can(c, P.now)) return;
    let gone = false;
    readNow(root, false)
      .then((now) => !gone && setPlace(placeIn(now?.tasks ?? [], task)))
      // its place in Now is one fact among others, and the page stands without it
      .catch(() => {});
    return () => {
      gone = true;
    };
  }, [day]);

  const listAsks = can(c, P.listAsks);
  useEffect(() => {
    if (listAsks && openAsks.value === null) void refreshAsks();
  }, [listAsks]);

  const status = read?.status ?? null;
  const subtasks = read?.subtasks ?? [];
  const run = status?.run;
  const known = card?.task;
  const tracked = tracker?.task;
  const ref = {
    id: known?.id || task,
    title: known?.title || tracked?.ref?.title || status?.shipment?.title,
    url: known?.url || tracked?.ref?.url || status?.shipment?.url,
  };

  const request = requestOf(card, status);
  // the header's own word for it, so that a text never says another
  useEffect(() => rememberRequests([request]), [request?.url, request?.state, request?.checks, request?.draft, request?.heldBy, request?.landedOn]);

  const asking = listAsks && !!openAsks.value?.some(asksOf(task));
  const question = asking || asksYou(card?.progress);
  const held = question
    ? "Its agent waits for your answer, and would take a message as one."
    : waitsInPane(card?.progress)
      ? HELD
      : card?.agentHere === false
        ? "No agent is open on this task."
        : undefined;
  const file = (a: Artifact) => fileHref(root, task, a);
  const send = async (text: string) => {
    const r = await api.runs.forward({ project: root, task, text });
    return r.note ? `Sent to the agent. ${r.note}` : "Sent to the agent.";
  };
  const calls: MoveCalls = {
    preview: async () => (await api.runs.finish({ project: root, task, preview: true })).preview,
    confirm: async (head) => {
      const r = await api.runs.finish({ project: root, task, confirmHead: head });
      return r.commit ? `Finished. Merged as ${r.commit.slice(0, 7)}.` : "Finished.";
    },
    start: async () => {
      const r = await api.runs.start({ project: root, token: task, mode: StartMode.SHIP });
      return startReply(r, task) || `Started on ${r.branch || "its branch"}.`;
    },
    resume: async () => {
      const r = await api.runs.resume({ project: root, task });
      return r.attached ? `Batch ${r.batch} is still running.` : `Batch ${r.batch} resumed.`;
    },
    send,
  };
  // with the card not read, what the run and the inbox say still stands
  const panel = card ?? (run || asking ? create(TaskCardSchema, { task: { id: task } }) : null);
  const actions = bundleActions(root, card?.bundle ? task : "", changed);
  const waits = waitsOf(card);
  const rounds = card?.rounds ?? [];
  // no branch here is an answer of its own, and a read that failed or may not be made says nothing
  const here = !can(c, P.status) ? true : read ? !!read.status || !!read.error : undefined;

  return (
    <article class="f-taskpage">
      <TaskHeader
        task={ref}
        back={wayBack(cameFrom.value)}
        pr={request}
        servers={serversOf(card)}
        progress={card?.progress}
        created={tracked?.created}
      />
      <SourceNotice />
      {got?.error && <Notice tone="bad">The task was not read: {got.error}</Notice>}
      {read?.error && <Notice tone="bad">Its run was not read: {read.error}</Notice>}
      {can(c, P.card) && !got && (
        <>
          <Skeleton of="panel" />
          <Skeleton of="text" quiet />
        </>
      )}
      {/* it stays while no question is open, or an answer that was refused as its question closed would go unsaid */}
      {listAsks && <AskCards of={asksOf(task)} />}
      {panel && (
        <MovePanel
          card={panel}
          project={root}
          may={{ finish: can(c, P.finish), start: can(c, P.start), resume: can(c, P.resume), forward: can(c, P.forward) }}
          calls={calls}
          run={run}
          here={here}
          asking={asking}
          inbox={hrefTo(root, { page: "inbox" })}
          waits={waits}
          handoff={card?.handoff && file(card.handoff)}
          changed={changed}
        />
      )}
      <div class="cols">
        <div class="main">
          {card?.bundle && <Bundle members={card.bundle.members} project={root} actions={actions} open />}
          {rounds.length > 0 && (
            <Part title="Last review">
              <Findings
                rounds={rounds}
                href={(r) => (r.file ? file(r.file) : "")}
                readFix={
                  can(c, P.findingFix)
                    ? (r, f) => api.artifacts.getFindingFix({ project: root, task, round: r.file?.name ?? "", finding: f.id })
                    : undefined
                }
              />
            </Part>
          )}
          {!!card?.verdicts.length && (
            <Part title="Verdict">
              <Verdicts verdicts={card.verdicts} href={(v) => (v.file ? file(v.file) : "")} />
            </Part>
          )}
          {subtasks.length > 0 && (
            <Part title="Subtasks">
              <Subtasks subtasks={subtasks} project={root} />
            </Part>
          )}
          {waits.length > 0 && (
            <Part title="Depends on">
              <ul class="f-rows">
                {waits.map((t) => (
                  <li key={t.id}>
                    <TaskLink task={t} project={root} opens="over" />
                  </li>
                ))}
              </ul>
            </Part>
          )}
          {!!card?.questions.length && (
            <Part title="Questions">
              <AnsweredRows asks={card.questions} />
            </Part>
          )}
          {tracker && got && <TaskText read={tracker} open={!card?.plan} again={changed} />}
        </div>
        <div class="aside">
          <Part title="Details">
            <Details card={card} status={status} place={place} project={root} />
            {/* a lead's own sign-off is in its bundle's list */}
            {card && !card.bundle && <SignOff task={task} signOff={card.signOff} actions={actions} />}
            {card?.partOpen && can(c, P.declarePart) && <PartTick card={card} project={root} task={task} done={changed} />}
            {can(c, P.status) && !read && <p class="f-small f-muted">Reading its run</p>}
          </Part>
          {(tracked || card) && <TrackerFacts task={tracked} card={card} url={ref.url ?? ""} shown={[ref.url ?? "", tracked?.ref?.url ?? "", tracked?.ref?.apiUrl ?? "", request?.url ?? ""]} />}
          {hasFiles(card) && (
            <Part title="Files">
              <FileList card={card!} href={file} />
            </Part>
          )}
          {((!!card?.explains.length && can(c, P.getRecord)) || mayExplain()) && (
            <Part title="Explains">
              {!!card?.explains.length && <ExplainLinks records={card.explains} project={root} />}
              <ExplainTask project={root} task={task} />
            </Part>
          )}
        </div>
      </div>
      {card && <CardServices runs={card.services} outside={card.outside} project={root} changed={changed} />}
      {status && <RunFlow status={status} asking={question || waitsInPane(card?.progress)} />}
      {run && can(c, P.forward) && (
        <Part title="Message its agent">
          <MessageBox
            label={`Message to the agent of ${task}`}
            placeholder={`/f10:ship ${task}, or a note`}
            multiline
            held={held}
            value={note}
            project={root}
            onInput={setNote}
            send={async (text) => {
              const said = await send(text.trim());
              setNote("");
              return said;
            }}
          />
        </Part>
      )}
    </article>
  );
}
