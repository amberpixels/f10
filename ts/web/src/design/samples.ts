import { create, fromJson, type MessageInitShape, toJson } from "@bufbuild/protobuf";
import { timestampFromMs } from "@bufbuild/protobuf/wkt";

import { AgentSchema, AgentStatus, WorkspaceSchema } from "../../../gen/agents/v1/agents_pb";
import { AnswerSource, AskSchema, QuestionSchema } from "../../../gen/agents/v1/asks_pb";
import {
  ArtifactSchema,
  CardActionKind,
  CardActionSchema,
  CardFindingSchema,
  CardVerdictSchema,
  FindingsRoundSchema,
  FixPlace,
  GetFindingFixResponseSchema,
  TaskCardSchema,
  ArtifactNoteSchema,
  ArtifactTone,
  BrowsedArtifactSchema,
} from "../../../gen/f10/v1/artifacts_pb";
import { BoardSchema, BundleMemberSchema, FeedRowSchema, NextSchema, PrRefSchema, ProgressSchema, RowSchema, SignOffSchema } from "../../../gen/f10/v1/board_pb";
import {
  CandidateWhySchema,
  DayCandidateSchema,
  DayMovedSchema,
  DayCarriedSchema,
  DaySchema,
  DayTaskSchema,
  DayTaskState,
  type Day,
  PickAnswerSchema,
  PickChoiceSchema,
  PickSchema,
  PickState,
  PickTaskSchema,
  PickWay,
} from "../../../gen/f10/v1/day_pb";
import { DayGroupSchema, DayWindowSchema } from "../../../gen/f10/v1/events_pb";
import { KnownProjectSchema, SettingSchema, SettingsFlowSchema, SettingsSchema } from "../../../gen/f10/v1/projects_pb";
import { GetRecordResponseSchema, MovedState, RecordKind } from "../../../gen/f10/v1/records_pb";
import { CheckSchema, FinishPreviewSchema, GateSchema, HeadChecksSchema, PhaseStatus, RunSchema, RunStatusSchema, ShipmentSchema } from "../../../gen/f10/v1/runs_pb";
import { ListServicesResponseSchema, OutsideServerSchema, ServiceDeclSchema, ServiceRunSchema, ServiceState } from "../../../gen/f10/v1/services_pb";
import { TaskRefSchema, TaskSchema } from "../../../gen/f10/v1/tasks_pb";
import { type Now, NowCalendarSchema, NowHeldSchema } from "../../../gen/f10/v1/now_pb";
import { addDays, dateIn } from "../day";
import { nowOf } from "../nowOf";
import { SampleFiles } from "../settings/sample";
import { type Listing, listingOf } from "../now/read";
import type { TaskItem } from "../task/TaskRow";
import type { Finishing } from "../now/DayFinish";
import { type Item, itemsOf, type Size } from "../now/order";

// The one project every page is about: a ferry company's booking site, which
// nobody has. Times are counted from now, so that a sample never grows old.

const MAIN = "/code/harbor";
/** The sample project, as a page names one: by its main checkout. */
export const P = MAIN;
const known = (name: string, owner = "acme") =>
  create(KnownProjectSchema, { id: `github.com/${owner}/${name}`, name, slug: owner === "acme" ? name : `${owner}-${name}`, checkout: `/code/${owner === "acme" ? "" : `${owner}/`}${name}` });
const ZONE = "Europe/Lisbon";
const NOTION = "https://www.notion.so/acme/harbor";
const now = Date.now();
export const min = (n: number) => timestampFromMs(now - n * 60_000);
const hub = (n: number) => `https://github.com/acme/harbor/pull/${n}`;
export const gitlabMr = "https://gitlab.com/acme/harbor/-/merge_requests/92";

export const ref = (id: string, title = "", url = NOTION) => create(TaskRefSchema, { id, title, url });
export const pr = (number: number, checks = "", state = "open") => create(PrRefSchema, { number, checks, state, url: hub(number) });
/** A merged request, delivered to main or still held by a task or a branch. */
export const mergedPr = (number: number, heldBy = "") => create(PrRefSchema, { number, state: "merged", url: hub(number), heldBy, landedOn: heldBy ? "" : "main" });
export const progress = (o: MessageInitShape<typeof ProgressSchema>) => create(ProgressSchema, o);
export const you = (step: string, move: string, o: MessageInitShape<typeof ProgressSchema> = {}) => progress({ step, mover: "person", viewer: true, move, ...o });

const T = {
  delays: "Timetable tab that shows the delays of each sailing",
  dates: "Reopened tickets keep their first finish date",
  mask: "Mask customer data in the dev database",
  fares: "Fare editor: one control kit for every field",
  links: "Short sign-in links in boarding texts",
  rules: "Replace fare sections with rules per route type",
};

export const suggestions = [
  { id: "HB-221", title: T.delays, why: "Built, your move" },
  { id: "HB-175", title: T.rules, why: "Follow-up of HB-221" },
  { id: "HB-219", title: T.dates },
];
/** What the finder knows here, and what only the tracker does. */
export const found = [ref("HB-221", T.delays), ref("HB-175", T.rules), ref("HB-219", T.dates), ref("HB-250", "Rename the port field")];
export const foundOnTracker = [ref("HB-88", "Print the timetable for the pier")];
export const flows = [
  { value: "Project default", hint: "plan, build, review, PR, finish" },
  { value: "local", hint: "Stops before anything is pushed" },
  { value: "prose", hint: "For docs: build, cleanup, PR" },
];
export const models = [
  { value: "Opus", group: "Claude" },
  { value: "Sonnet", group: "Claude" },
  { value: "Haiku", group: "Claude" },
  { value: "Local model", group: "Other", disabled: true, hint: "Not set up on this machine" },
];
export const offices = ["Athens", "Berlin", "Cairo", "Dublin", "Kyiv", "Lisbon", "New York", "Oslo", "Rome", "San Jose"];
export const log = Array.from({ length: 40 }, (_, i) => `GET /timetable?week=${i} 200 in ${10 + i}ms`).join("\n");

export const items: TaskItem[] = [
  { task: ref("HB-221", T.delays), pr: pr(386, "green"), progress: you("built", "review it again: 1 commit came after the review") },
  {
    task: ref("HARBOR-12345", "A long id, and a title long enough to need a second line in every width but the widest of them all"),
    pr: pr(352, "red"),
    progress: you("built", "it conflicts with main, and an agent can settle that"),
  },
  { task: ref("HB-219", T.dates), pr: pr(384, "pending"), progress: progress({ step: "reviewed", round: 2, mover: "agent", move: "fixing 2 review findings" }) },
  { task: ref("HB-207", T.mask), pr: pr(379, "green"), progress: progress({ step: "reviewed", mover: "person", who: "Mara", move: "approve it" }) },
  { task: ref("HB-198", T.fares, ""), progress: progress({ step: "planned", mover: "blocked", move: "waiting on HB-207" }) },
  { title: "A request that names no task", pr: { number: 351, url: hub(351), state: "open" } },
  { task: ref("HB-175", T.rules), pr: mergedPr(350), progress: progress({ step: "done" }) },
];

export const members = [
  create(BundleMemberSchema, {
    task: ref("HB-198", T.fares),
    progress: progress({ step: "reviewed", round: 2, mover: "agent" }),
    signOff: create(SignOffSchema, { who: "Mara", given: true }),
  }),
  create(BundleMemberSchema, {
    task: ref("HB-219", T.dates),
    progress: progress({ step: "built", move: "ships with HB-198" }),
    signOff: create(SignOffSchema, { who: "You", viewer: true }),
    pr: mergedPr(361, "HB-198"),
  }),
  create(BundleMemberSchema, { task: ref("HB-220", "A member nobody has to accept"), progress: progress({ step: "ready" }) }),
];

const server = (service: string, state: ServiceState, o: MessageInitShape<typeof ServiceRunSchema> = {}) =>
  create(ServiceRunSchema, { service, state, task: ref("HB-221", T.delays), declared: true, run: service, startedBy: "agent", startedAt: min(120), stateAt: min(4), ...o });
export const servers = [
  server("web", ServiceState.READY, { port: 3221, url: "http://localhost:3221", startedBy: "person" }),
  server("api", ServiceState.STARTING, { port: 4221, url: "http://localhost:4221", startedBy: "dashboard" }),
  server("worker", ServiceState.EXITED, { exitCode: 1 }),
  server("seed", ServiceState.EXITED, { exitCode: 0 }),
  server("docs", ServiceState.STOPPED, { port: 5221, note: "node (pid 4242) still listens on port 5221" }),
  server("mail", ServiceState.GONE, { declared: false }),
  server("assets", ServiceState.NOT_STARTED, { run: "", port: 6221 }),
];
export const shared = server("postgres", ServiceState.READY, { task: undefined, port: 5432, url: "http://localhost:5432" });
export const outside = create(OutsideServerSchema, { command: "node", pid: 4211, dir: MAIN, port: 5173, url: "http://localhost:5173" });
export const services = create(ListServicesResponseSchema, {
  declared: ["web", "api", "worker", "seed", "docs", "assets", "postgres"].map((name) => create(ServiceDeclSchema, { name, shared: name === "postgres" })),
  runs: servers,
  shared: [shared],
  outside: [outside],
});

const dayTask = (id: string, title: string, o: MessageInitShape<typeof DayTaskSchema>) =>
  create(DayTaskSchema, { task: ref(id, title), state: DayTaskState.PLANNED, additions: 120, deletions: 14, ...o });
const next = (command: string) => create(NextSchema, { command });

export const today: string = dateIn(ZONE, now);
const dayBefore = (date: string) => {
  const d = new Date(`${date}T00:00:00Z`);
  d.setUTCDate(d.getUTCDate() - 1);
  return d.toISOString().slice(0, 10);
};
const yesterday = dayBefore(today);

/** A day that has every kind of task. */
export const day = create(DaySchema, {
  date: today,
  zone: ZONE,
  saved: true,
  editable: true,
  earlier: yesterday,
  next: "HB-214",
  handOrder: true,
  checkedAt: min(1),
  groups: [
    create(DayGroupSchema, { name: "merge now", reason: "reviewed and green, with nothing to wait for" }),
    create(DayGroupSchema, { name: "read closely", reason: "it touches sign-in" }),
  ],
  tasks: [
    dayTask("HB-201", "Boarding passes load in one request", { state: DayTaskState.FINISHED, pr: mergedPr(370), landedAt: min(120), progress: progress({ step: "done" }) }),
    dayTask("HB-214", T.links, {
      pr: pr(381, "green"),
      progress: you("ready", "sanity check and merge"),
      next: next("f10 finish HB-214"),
      group: "read closely",
      note: "After the deploy, set up the short domain and its certificate, check one text on a real phone, and only then turn the switch on.",
      additions: 346,
      deletions: 31,
    }),
    dayTask("HB-221", T.delays, {
      pr: pr(386, "green"),
      progress: you("built", "review it again: 1 commit after the review"),
      next: next("/f10:review HB-221"),
      after: [ref("HB-207", T.mask)],
      window: create(DayWindowSchema, { end: min(-25), zone: ZONE }),
      alone: true,
    }),
    dayTask("HB-198", T.fares, {
      pr: pr(360, "red"),
      progress: you("built", "review it", { holds: ["checks-red"] }),
      settle: "/f10:ci HB-198",
      carried: create(DayCarriedSchema, { from: yesterday, reason: "users were on" }),
      group: "read closely",
      note: "Tell support before it ships",
      members,
    }),
    dayTask("HB-230", "A task nobody has started", { progress: you("idea", "start it"), next: next("f10 start HB-230"), untouched: true, movedAt: min(9 * 24 * 60) }),
    dayTask("HB-219", T.dates, { pr: pr(384, "pending"), progress: progress({ step: "built", mover: "agent", move: "fixing 2 review findings" }), note: "Wait for the migration", noteOutdated: true }),
    dayTask("HB-207", T.mask, { pr: pr(379, "green"), progress: progress({ step: "reviewed", mover: "person", who: "Mara", move: "approve it" }) }),
    dayTask("HB-216", "Mask crew records in the dev database", { state: DayTaskState.CLOSED, pr: pr(382, "", "closed") }),
  ],
  moved: [create(DayMovedSchema, { task: ref("HB-240", "Crew rosters by port"), to: today, reason: "deploys alone" })],
  candidates: [
    create(DayCandidateSchema, { task: ref("HB-240", "Crew rosters by port"), putOff: true, putOffAt: min(200), reason: "it deploys alone" }),
    create(DayCandidateSchema, { task: ref("HB-250", "Rename the port field") }),
  ],
  candidatesMore: 11,
});
export const nextUp = [
  create(DayCandidateSchema, { task: ref("HB-205", "Fare editor on phones") }),
  create(DayCandidateSchema, { task: ref("HB-250", "Rename the port field") }),
  create(DayCandidateSchema, { task: ref("HB-202", "Reminders on a schedule") }),
];
/** A Now that has every kind of task. */
export const nowFrom = (d: Partial<Day>) => nowOf(d, { nextUp: d.tasks?.length ? nextUp : [], finishedSince: d.tasks?.length ? min(180) : undefined, many: (d.tasks?.length ?? 0) > 5 });
export const listing = listingOf(nowFrom(day));
/** onWorkday is a Now read on a working day: a task left over, one that is back, one due today, and one put off since the morning. */
export function onWorkday(n: Now): Now {
  const marks: Partial<Now["tasks"][number]>[] = [
    { must: true, yours: ["must"], window: create(DayWindowSchema, { end: min(-45), zone: ZONE }) },
    { leftOverSince: addDays(today, -1) },
    { carried: create(DayCarriedSchema, { from: addDays(today, -1), reason: "crews were on", stage: "ready", next: "only the merge is left" }) },
  ];
  const tasks = n.tasks.map((t, i) => ({ ...t, ...marks[i] }));
  const held = [create(NowHeldSchema, { task: ref("HB-240", "Crew rosters by port"), putOff: true, at: min(30), reason: "it deploys alone", backOn: addDays(today, 1) })];
  return { ...n, tasks, held, calendar: create(NowCalendarSchema, { date: today, zone: ZONE, working: true, startsAt: min(400), changesAt: min(-600) }) };
}

/** What landed, for the page of what was finished. */
export const landed = [
  { task: ref("HB-190", "Ports load from one table"), pr: mergedPr(351), landedAt: min(50 * 60) },
  { task: ref("HB-188", "Which ports still use the old sign?"), landedAt: min(26 * 60) },
  { task: ref("HB-201", "Boarding passes load in one request"), pr: mergedPr(370), landedAt: min(120) },
];

export const emptyDay = create(DaySchema, { date: today, zone: ZONE, editable: true });
/** A day on which nothing is the person's move. */
export const quietDay = create(DaySchema, { ...day, tasks: day.tasks.filter((t) => ["HB-219", "HB-207", "HB-201"].includes(t.task?.id ?? "")), handOrder: false });
export const pastDay = create(DaySchema, { ...day, date: yesterday, earlier: "", later: today, editable: false, handOrder: false, candidates: [], candidatesMore: 0 });

const NAMES: [string, string][] = [
  ["Short sign-in links in boarding texts, behind a switch", "Short links"],
  ["Timetable tab that shows the delays of each sailing", "Delays tab"],
  ["Refund email names the wrong port", "Refund typo"],
  ["Replace fare sections with rules that are set per route type", "Fare rules"],
  ["Seat map loads once per visit instead of on every step", "Seat map"],
  ["Reopened tickets keep the date they were first finished", "Finish dates"],
  ["Rename the crew flag in the sign-in settings", "Crew flag"],
  ["Fare editor: one control kit, label row, comments and an AI field for every document", "Fare editor"],
  ["Mask the personal data of customers in the dev database", "Mask customers"],
  ["Mask crew records in the dev database", ""],
];
const MOVERS = [
  you("ready", "merge it"),
  you("built", "review it"),
  progress({ step: "built", mover: "agent", move: "working on it" }),
  progress({ step: "reviewed", mover: "person", who: "Mara", move: "approve it" }),
  undefined,
];

/** A Case is a day for the timelines: a word per task, its size, "!" where it ships alone and "<n" where it lands after task n. */
const CASES: [string, string, number][] = [
  ["One task", "M", 0],
  ["Seven", "M M M<1 M M M M<3", 2],
  ["Eleven, all sizes", "L S S M S<1 M<1 S !XL M S<9 S", 3],
  ["Twenty, sizes not known", Array(20).fill("?").join(" "), 4],
  ["Twenty of all sizes", "S S S S S S S M M L XL M<1 S<1 S !L M M<9 S L<17 M", 4],
  ["A chain of twenty", Array.from({ length: 20 }, (_, i) => (i ? `M<${i}` : "M")).join(" "), 0],
  ["Twenty large ones", Array(20).fill("L").join(" "), 0],
];

export const timelines: { name: string; listing: Listing; items: Item[] }[] = CASES.map(([name, words, done]) => {
  const specs = words.split(" ").map((w) => /^(!?)([A-Z?]+)(?:<(\d+))?$/.exec(w)!);
  const id = (i: number) => `HB-${200 + i}`;
  const d = create(DaySchema, {
    next: id(1),
    tasks: [
      ...Array.from({ length: done }, (_, i) => dayTask(`HB-${100 + i}`, "Landed", { state: DayTaskState.FINISHED })),
      ...specs.map(([, alone, , after], i) =>
        dayTask(id(i + 1), NAMES[i % 10][0], {
          label: NAMES[i % 10][1],
          alone: !!alone,
          after: after ? [ref(id(Number(after)))] : [],
          progress: MOVERS[Math.floor((i * 5) / specs.length)],
        }),
      ),
    ],
  });
  return { name, listing: listingOf(nowOf(d)), items: itemsOf(d).map((x, i) => (specs[i][2] === "?" ? x : { ...x, size: specs[i][2] as Size, known: true })) };
});

const finishing = (o: Partial<Finishing>): Finishing => ({ task: "HB-214", card: null, preview: null, looking: false, busy: false, error: null, ...o });
export const preview = (o: MessageInitShape<typeof FinishPreviewSchema> = {}) =>
  create(FinishPreviewSchema, { does: "merge", pr: hub(381), prNumber: 381, head: "495de050aa", checks: create(HeadChecksSchema, { state: "green" }), ...o });
const finishCard = (kind: CardActionKind) =>
  create(TaskCardSchema, { after: ref("HB-207", T.mask), pr: pr(381, "green"), actions: [create(CardActionSchema, { kind })] });
export const finishings: [string, Finishing][] = [
  ["Reading what it would do", finishing({ looking: true })],
  ["Ready to confirm", finishing({ card: finishCard(CardActionKind.FINISH), preview: preview() })],
  ["Sent", finishing({ preview: preview(), busy: true })],
  [
    "Failed checks",
    finishing({
      preview: preview({
        checks: create(HeadChecksSchema, { state: "red", failed: [create(CheckSchema, { name: "lint", url: "https://ci.example/lint" }), create(CheckSchema, { name: "test" })] }),
      }),
    }),
  ],
  ["Only a person merges", finishing({ card: finishCard(CardActionKind.OPEN_PR) })],
  ["Refused", finishing({ error: { reason: "Its head moved since it was shown.", fix: "look again" } })],
];

const candidate = (id: string, title: string, o: MessageInitShape<typeof DayCandidateSchema> = {}) => create(DayCandidateSchema, { task: ref(id, title), ...o });
export const candidates = [
  candidate("HB-240", "Crew rosters by port", { pr: pr(377, "green"), progress: you("ready", "merge it"), putOff: true, putOffAt: min(180), reason: "deploys alone", why: create(CandidateWhySchema, { rule: "put off", text: "put off" }) }),
  candidate("HB-233", "Cabin plans open on the right deck", { pr: pr(391, "green"), progress: you("reviewed", "merge it"), priority: "high", why: create(CandidateWhySchema, { rule: "open", text: "open PR" }) }),
  candidate("HB-236", "Late arrivals are shown on the pier screens", { progress: progress({ step: "planned", mover: "agent", move: "building it" }), priority: "medium" }),
  candidate("HB-250", "Rename the port field", { priority: "low", why: create(CandidateWhySchema, { rule: "followup", text: "follow-up of", related: ref("HB-221", T.delays) }) }),
  candidate("HB-252", "Refund emails name the sailing", { removed: true, reason: "waits for the new texts" }),
];
export const hiddenCandidates = [candidate("HB-190", "Dark mode for the printed tickets", { hidden: true })];

const worktree = (id: string) => `${MAIN}.${id}-slug`;
export const ask = create(AskSchema, {
  id: "ask-1",
  agent: "claude-hb-198",
  askedAt: min(6),
  labels: { main: MAIN, worktree: worktree("HB-198"), task: "HB-198", batch: "12" },
  questions: [
    create(QuestionSchema, {
      n: 1,
      text: "Who should get a reminder?",
      options: ["the person who booked - one message per booking", "every passenger with an email - up to 9 messages for one booking", "nobody"],
    }),
    create(QuestionSchema, { n: 2, text: "What should the subject say?" }),
  ],
});
export const oneQuestion = create(AskSchema, { ...ask, id: "ask-2", agent: "claude-hb-207", labels: { main: MAIN, task: "HB-207" }, questions: [create(QuestionSchema, { n: 1, text: "Merge it now?", options: ["merge now - it deploys at once", "wait"] })] });
export const answered = create(AskSchema, {
  id: "ask-0",
  agent: "claude-hb-207",
  labels: { main: MAIN, task: "HB-207" },
  askedAt: min(58),
  questions: [create(QuestionSchema, { n: 1, text: "Mask the notes too?", options: ["yes - a note can name a passenger", "no"], answer: "yes - a note can name a passenger" })],
  answer: "1. yes - a note can name a passenger",
  answeredBy: AnswerSource.API,
  answeredAt: min(50),
  deliveredAt: min(50),
});
export const answeredTwo = create(AskSchema, {
  ...ask,
  id: "ask-3",
  askedAt: min(95),
  questions: [create(QuestionSchema, { ...ask.questions[0], answer: "nobody" }), create(QuestionSchema, { ...ask.questions[1], answer: "Your sailing is tomorrow" })],
  answer: "1. nobody 2. Your sailing is tomorrow",
  answeredBy: AnswerSource.ASKS,
  answeredAt: min(90),
});
export const answeredInWords = create(AskSchema, {
  ...answered,
  id: "ask-4",
  askedAt: min(130),
  questions: [create(QuestionSchema, { n: 1, text: "Merge it now?", options: ["merge now - it deploys at once", "wait"] })],
  answer: "Merge it after the evening sailing, and tell the harbour office first.",
  answeredBy: AnswerSource.PANE,
  answeredAt: min(120),
  deliveredAt: min(120),
});
export const closedAsk = create(AskSchema, { ...oneQuestion, id: "ask-5", askedAt: min(170), answeredBy: AnswerSource.CANCELLED, answeredAt: min(160) });
export const answeredList = [answered, answeredTwo, answeredInWords, closedAsk];

export const workspaces = [
  create(WorkspaceSchema, { id: "w0", label: "harbor", path: MAIN }),
  ...["HB-198", "HB-219", "HB-236", "HB-201"].map((id) => create(WorkspaceSchema, { id, label: id, path: worktree(id) })),
];
const agent = (id: string, status: AgentStatus) => create(AgentSchema, { name: `claude-${id.toLowerCase()}`, paneId: `p-${id}`, workspaceId: id, status });
export const agents = [
  create(AgentSchema, { name: "claude", paneId: "p-main", workspaceId: "w0", status: AgentStatus.IDLE }),
  agent("HB-198", AgentStatus.IDLE),
  agent("HB-219", AgentStatus.WORKING),
  agent("HB-236", AgentStatus.UNKNOWN),
  agent("HB-201", AgentStatus.DONE),
];

const gates = (at: number) =>
  ["implement", "pr", "review", "judge", "cleanup"].map((step, i) => create(GateSchema, { step, judged: step === "judge" ? "change" : "", state: i < at ? "done" : i === at ? "running" : "upcoming" }));
const run = (id: string, title: string, at: number, ship: PhaseStatus) =>
  create(RunStatusSchema, {
    run: create(RunSchema, { task: id, root: worktree(id), plan: PhaseStatus.DONE, ship, leaf: ["implement", "pr", "review", "judge", "cleanup"][at], updated: min(2) }),
    gates: gates(at),
    shipment: create(ShipmentSchema, { task: id, title }),
  });
export const runs = [
  run("HB-198", T.fares, 2, PhaseStatus.RUNNING),
  run("HB-219", T.dates, 2, PhaseStatus.RUNNING),
  run("HB-236", "Late arrivals are shown on the pier screens", 0, PhaseStatus.RUNNING),
  run("HB-201", "Boarding passes load in one request", 5, PhaseStatus.DONE),
];

const file = (kindName: string, name: string, o: MessageInitShape<typeof ArtifactSchema> = {}) =>
  create(ArtifactSchema, { kindName, name, modified: min(90), contentType: "text/markdown", ...o });
export const verdicts = [
  create(CardVerdictSchema, { file: file("verdict", "1.md"), judged: "plan", verdict: "rethink", reason: "The delays are already in the feed, so no second store is needed", done: "asked" }),
  create(CardVerdictSchema, { file: file("verdict", "2.md"), judged: "change", verdict: "proceed with changes", reason: "Right shape, and one query runs per row", done: "2 changes built" }),
];
export const rounds = [
  create(FindingsRoundSchema, {
    file: file("findings", "round-1.md"),
    round: 1,
    reviewer: "local",
    findings: [create(CardFindingSchema, { id: "1", title: "A cancelled sailing shows as on time", severity: "major", verdict: "fixed", where: "timetable/delays.go:41" })],
  }),
  create(FindingsRoundSchema, {
    file: file("findings", "round-2.md"),
    round: 2,
    reviewer: "local",
    findings: [
      create(CardFindingSchema, { id: "1", title: "The tab reads the whole season on every open", severity: "major", verdict: "fixed", where: "timetable/tab.go:88" }),
      create(CardFindingSchema, { id: "2", title: "The empty week has no words of its own", severity: "minor", verdict: "skipped", reason: "the page above says it" }),
      create(CardFindingSchema, { id: "3", title: "Delays under a minute are hidden", severity: "minor", verdict: "ask", reason: "nothing says from when a delay counts" }),
      create(CardFindingSchema, { id: "4", title: "A port with no pier fails to load", severity: "minor" }),
    ],
  }),
];

/** A round whose findings hold everything a file can say. */
export const wholeRound = create(FindingsRoundSchema, {
  round: 1,
  reviewer: "local",
  verdict: "findings",
  findings: [
    {
      id: "1.1", title: "A page past the end shows an empty table", severity: "major", where: "fares/list.go:44-50, fares/list_test.go:12", verdict: "fix",
      summary: "the page number is never checked", body: "The handler takes `page` as sent, so a client that kept an old link asks for rows that are gone.",
      failure: "page 9 of 2 answers 200 with no rows", confidence: "confirmed", proposedFix: "answer with the last page, and test it",
      changed: "a page past the end is answered with the last one", commit: "4ff1d34aa0",
    },
    { id: "1.2", title: "The newest fare should come first", severity: "minor", where: "fares/list.go:61", verdict: "skip", question: "Newest first, or by route?", answer: "by route, as it is", reason: "the dispatchers read the list by route" },
    { id: "1.3", title: "The export has no limit", severity: "minor", where: "fares/export.go:20", verdict: "ask", question: "Cut the export at 10,000 rows?", confidence: "plausible" },
    { id: "1.4", title: "A test name says nothing", severity: "nit", where: "fares/list_test.go:3" },
  ],
  rules: [
    { text: "the list answers within a second", state: "held", note: "a run over 20,000 fares" },
    { text: "no page is ever empty", state: "broken", note: "1.1" },
    { text: "the export opens in a spreadsheet", state: "not settled", note: "not run" },
  ],
  sections: [{ title: "Categories", text: "- correctness and logic: 3\n- tests and docs: 1" }],
});
/** Where the commit of its fix is now. */
export const fix = create(GetFindingFixResponseSchema, {
  place: FixPlace.REWRITTEN, commit: "b81c02ed11", recorded: "4ff1d34aa0", pushed: true, url: "https://github.com/acme/harbor/commit/b81c02ed11",
  diff: {
    commit: "4ff1d34aa0", others: ["fares/doc.md"],
    text: "diff --git a/fares/list.go b/fares/list.go\n--- a/fares/list.go\n+++ b/fares/list.go\n@@ -44,3 +44,4 @@ func list(w http.ResponseWriter, r *http.Request) {\n \tpage := pageOf(r)\n-\trows := all[page*size : (page+1)*size]\n+\tpage = min(page, last(all))\n+\trows := all[page*size : min((page+1)*size, len(all))] // the last page may be short, and is never empty\n \trender(w, rows)",
  },
});

export const card = create(TaskCardSchema, {
  questions: [answered, answeredInWords],
  task: ref("HB-221", T.delays),
  pr: pr(386, "green"),
  progress: you("built", "review it again: 1 commit came after the review"),
  plan: file("plan", "HB-221.md", { title: "Plan" }),
  handoff: file("handoff", "HB-221.md"),
  files: [
    { file: file("brief", "HB-221"), name: "Debug brief", note: "Cause confirmed" },
    { file: file("plan", "HB-221.md"), name: "Plan" },
    { file: file("plan", "HB-221.1.md", { archived: true }), name: "Earlier plan", earlier: true },
    { file: verdicts[1].file, name: "Verdict", note: "Proceed with changes" },
    { file: verdicts[0].file, name: "Verdict", note: "Rethink", earlier: true },
    { file: rounds[1].file, name: "Review round 2", note: "4 findings" },
    { file: rounds[0].file, name: "Review round 1", note: "1 finding", earlier: true },
    { file: file("handoff", "HB-221.md"), name: "Handoff" },
  ],
  verdicts,
  rounds,
  after: ref("HB-207", T.mask),
  services: servers.slice(0, 2),
  signOff: create(SignOffSchema, { who: "You", viewer: true }),
  actions: [create(CardActionSchema, { kind: CardActionKind.FINISH })],
});
/** A step f10 takes itself, and one that takes longer than usual. */
export const testing = progress({ step: "reviewed", mover: "daemon", move: "testing before the push", since: min(2), slowAt: min(-13) });
export const slowCi = progress({ step: "ready", mover: "daemon", move: "waiting for CI", since: min(24), slowAt: min(8), look: `${hub(386)}/checks` });
/** Cards of one task on each kind of move. */
export const cards = {
  you: card,
  agent: create(TaskCardSchema, { ...card, progress: progress({ step: "built", mover: "agent", move: "fixing 2 review findings" }), actions: [] }),
  other: create(TaskCardSchema, { ...card, progress: progress({ step: "reviewed", mover: "person", who: "Mara", move: "approve it" }), actions: [] }),
  f10: create(TaskCardSchema, { ...card, progress: testing, actions: [] }),
  slow: create(TaskCardSchema, { ...card, progress: slowCi, actions: [] }),
  blocked: create(TaskCardSchema, { ...card, progress: progress({ step: "planned", mover: "blocked", move: "waiting on HB-207" }), actions: [] }),
};
export const bareCard = create(TaskCardSchema, { task: card.task, progress: you("idea", "start it"), actions: [create(CardActionSchema, { kind: CardActionKind.START })] });
export const task = create(TaskSchema, {
  ref: card.task,
  state: "In progress",
  created: min(60 * 24 * 11),
  labels: ["timetable"],
  properties: [
    { name: "Priority", value: "High" },
    { name: "Assignee", value: "Mara" },
    { name: "Quay", value: "North" },
    { name: "Design", value: "https://www.figma.com/design/k3/Timetable" },
  ],
  text: "Passengers call to ask whether a sailing is late.\n\n- A tab lists each sailing with its delay.\n- A cancelled one says so.\n\nThe feed is read since https://github.com/acme/harbor/pull/386, and [the harbour office's list](https://www.notion.so/acme/Delays-0123456789abcdef0123456789abcdef) has the words.\n",
});
export const planText = `# HB-221: Timetable tab

Design: normal - one page and one query

## Stages

1. **Read the delays.** The feed has them already, so nothing new is stored.
2. **Draw the tab.** One row per sailing, the late ones first.

| state | shown as |
|---|---|
| late | \`+12 min\` |
| cancelled | Cancelled |
`;

export const explain = create(GetRecordResponseSchema, {
  record: {
    kind: RecordKind.EXPLAIN,
    name: "HB-221",
    subject: "How a delay reaches the timetable",
    title: "How a delay reaches the timetable",
    asked: "is it just a cron job?",
    task: "HB-221",
    branch: "HB-221/timetable-tab",
    written: min(90),
    moved: { state: MovedState.COUNTED, commits: 4 },
  },
  text: "",
  intro: "The path from the harbour's feed to the page.",
  beats: [
    { text: "**The feed is read every minute.** `sailings.Poll` writes each change as a row and never edits one." },
    { text: "**A delay is worked out when it is asked for.** It is the last row against the planned time.", questions: [{ question: "Why not store it?", answer: "A corrected row would leave the stored one wrong." }] },
    { text: "**The page follows the rows.** A new one is sent to every open timetable." },
  ],
  settled: "It is no cron job: the page is told of each change.",
});
/** The same explain as it was first written. */
export const firstExplain = create(GetRecordResponseSchema, {
  ...explain,
  record: { ...explain.record!, name: "HB-221.1", written: min(60 * 24 * 2), read: 2, beats: 3 },
});
explain.versions = firstExplain.versions = [explain.record!, firstExplain.record!];
export const oldExplain = create(GetRecordResponseSchema, {
  record: { kind: RecordKind.EXPLAIN, name: "fares", subject: "Fare rules", title: "Fare rules", written: min(60 * 24 * 40), moved: { state: MovedState.UNKNOWN, reason: "the record names no commit" } },
  text: "# Fare rules\n\nA fare is the first rule that fits the route and the day.",
});
export const audit = create(GetRecordResponseSchema, {
  record: {
    kind: RecordKind.AUDIT,
    name: "autumn",
    subject: "since HB-198, the fare editor",
    base: "v41",
    commit: "4ff1d34aa0",
    reviewers: "booking, timetable, history",
    written: min(60 * 24 * 3),
    bugs: 1,
    findings: 2,
    moved: { state: MovedState.COUNTED, commits: 12 },
  },
  text: "",
  sections: [
    { blocks: [{ text: "window: since HB-198, the fare editor\nbase: v41\n" }] },
    { title: "Verdict", blocks: [{ text: "The booking side holds. The timetable works out a delay in two places." }] },
    {
      title: "Bugs",
      blocks: [
        {
          text: "### B1 - a cancelled sailing counts as on time - verified\n- where: delays.go:88\n- Its delay is empty, and empty reads as none.\n",
          finding: { number: "B1", ids: ["timetable-1"], title: "a cancelled sailing counts as on time", state: "verified", severity: "high", where: "delays.go:88", tasks: ["HB-221"] },
        },
      ],
    },
    {
      title: "Phases",
      blocks: [
        { text: "#### Cluster A - one delay (minor)\n" },
        { text: "- **timetable-1** (B1) - say cancelled\n", finding: { number: "B1", ids: ["timetable-1"], title: "say cancelled", severity: "high", sameAs: 1 } },
        { text: "- **timetable-2** - two helpers format a time\n  target: one helper\n", finding: { ids: ["timetable-2"], title: "two helpers format a time", severity: "low", where: "board.go:12, delays.go:40" } },
      ],
    },
    { title: "Pain map", blocks: [{ text: "- timetable: 2 review rounds against 1\n" }] },
    { title: "Probes" },
  ],
});
const kept = (kindName: string, keptAs: string, name: string, label: string, title: string, ago: number, task = keptAs) =>
  create(BrowsedArtifactSchema, { key: { kindName, keptAs, name }, label, title, task: task ? ref(task, title) : undefined, written: min(ago) });
/** The project's files as Artifacts lists them, newest first, some with a note. */
export const artifacts = [
  kept("plan", "HB-230", "HB-230", "Plan", "End-to-end checks for group bookings", 2),
  kept("findings", "HB-221", "1", "Review round 1", T.delays, 40),
  kept("verdict", "HB-198", "1", "Verdict", T.fares, 60),
  create(BrowsedArtifactSchema, { ...kept("explain", "", "HB-221", "Explain", "How a delay reaches the timetable", 90, "HB-221"), asked: "is it just a cron job?" }),
  kept("demo", "HB-221", "report.html", "Demo report", T.delays, 120),
  kept("brief", "the-quay-list-hangs", "the-quay-list-hangs", "Debug brief", "the-quay-list-hangs", 150, ""),
  kept("demo", "HB-198", "report.url", "Demo report, published", T.fares, 60 * 26),
  kept("audit", "", "autumn", "Audit", "since HB-198, the fare editor", 60 * 24 * 3, ""),
  kept("handoff", "HB-175", "archive/HB-175", "Handoff", T.rules, 60 * 24 * 4),
  kept("explain", "", "fares", "Explain", "Fare rules", 60 * 24 * 40, ""),
];
export const artifactNotes = ([
  [1, "3 found, 3 fixed", ArtifactTone.GOOD],
  [2, "Proceed with changes", ArtifactTone.CAREFUL],
  [3, "Its code changed since", ArtifactTone.CAREFUL],
  [5, "Cause confirmed", ArtifactTone.GOOD],
  [7, "2 findings", ArtifactTone.UNSPECIFIED],
] as const).map(([i, text, tone]) => create(ArtifactNoteSchema, { key: artifacts[i].key, text, tone }));
/** A demo report, whose first picture stands on its card. */
export const demoReport = `<h1>Delays on the timetable</h1><p>Each sailing has its delay.</p><img src="data:image/svg+xml,${encodeURIComponent('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 264 140"><path fill="#dde3dc" d="M0 0h264v140H0z"/><path fill="#74827d" d="M14 14h214v10H14zM14 32h166v10H14zM14 68h130v10H14z"/><path fill="#2f4fb8" d="M14 50h236v10H14z"/></svg>')}" alt="">`;
export const board = create(BoardSchema, {
  readerKnown: true,
  rows: items.flatMap((t, i) => (t.task ? [create(RowSchema, { key: t.task.id, task: { ref: ref(t.task.id, t.task.title) }, progress: t.progress, mine: i < 3, stage: t.progress?.step ?? "", where: t.pr ? { pr: t.pr } : undefined })] : [])),
  feed: {
    rows: [
      create(FeedRowSchema, { group: "merged", key: "HB-175", task: { ref: ref("HB-175", T.rules) }, pr: mergedPr(350), summary: "merged", at: min(30), mine: true, who: { person: "You" } }),
      create(FeedRowSchema, { group: "merged", key: "HB-220", task: { ref: ref("HB-220", "A member nobody has to accept") }, pr: mergedPr(362, "HB-198"), summary: "merged into HB-198", at: min(40), mine: true, who: { person: "You" } }),
      create(FeedRowSchema, { group: "updated", key: "HB-219", task: { ref: ref("HB-219", T.dates) }, pr: pr(384, "pending"), summary: "2 commits, checks are running", at: min(50), mine: true, who: { person: "You" } }),
      create(FeedRowSchema, { group: "new-tasks", key: "HB-250", task: { ref: ref("HB-250", "Rename the port field") }, summary: "written", at: min(200), who: { person: "Mara" } }),
      create(FeedRowSchema, { group: "started", key: "#351", pr: { ...pr(351), title: "A request that names no task" }, summary: "opened", at: min(240), who: { person: "Mara" } }),
    ],
    quiet: { count: 9 },
  },
  window: { since: min(60 * 6) },
});
export const emptyBoard = create(BoardSchema, { readerKnown: true, window: { since: min(60 * 6) } });

const offer = (id: string, title: string, section: string, o: MessageInitShape<typeof PickTaskSchema> = {}) =>
  create(PickTaskSchema, { task: ref(id, title), checkout: MAIN, section, line: `- ${title}`, ...o });
export const pick = create(PickSchema, {
  id: "pick-1",
  state: PickState.OPEN,
  date: today,
  zone: ZONE,
  checkout: MAIN,
  waiting: true,
  report: "## Yesterday\n\n- Boarding passes load in one request\n\n## Next\n\n<!-- next -->\n",
  projects: [
    {
      name: "harbor",
      tasks: [
        offer("HB-240", "Crew rosters by port", "near", { fixed: true, why: "It deploys alone." }),
        offer("HB-214", T.links, "near", { ticked: true, why: "Reviewed, and its checks pass.", pr: pr(381, "green") }),
        offer("HB-250", "Rename the port field", "start", { why: "Follow-up of the timetable tab." }),
      ],
    },
  ],
});
export const answeredPick = create(PickSchema, { ...pick, state: PickState.ANSWERED, answer: create(PickAnswerSchema, { way: PickWay.PAGE, at: min(3), picked: [create(PickChoiceSchema, { project: "harbor", tasks: ["HB-214"] })], text: "## Next\n\n- Short sign-in links in boarding texts" }) });

export const projects = [known("harbor"), known("lighthouse"), known("tides")];
export const manyProjects = [...projects, ...["anchor", "buoy", "compass", "dock", "ferry", "gangway"].map((name) => known(name))];
/** Two projects that both go by `pier`. */
export const piers = [known("pier", "north"), known("pier", "south")];

/** settings is what a project and the person are set to, over every setting there is. */
export const settings = (() => {
  const files = new SampleFiles();
  const written: [string, string][] = [
    ["project tracker.id", "HB-###"], ["project watch_ci", "on"], ["project merge_method", "rebase"], ["person reports", "notify"], ["project workdays", "on"],
  ];
  for (const [id, value] of written) files.put(id, value);
  const s = files.settings;
  const main = s.layers[0];
  main.file = files.entry("project watch_ci").writes;
  const origin = files.entry("project watch_ci").origin;
  // what the lists f10 config prints say of a setting that has no control
  s.project = s.project.filter((x) => x.key !== "flows" && !x.key.startsWith("agents."));
  s.project.push(
    create(SettingSchema, { key: "flows", value: "default: plan judge implement pr review:local judge cleanup pr finish", about: "The steps a task runs through", origin }),
    create(SettingSchema, { key: "agents.default", value: "sonnet:high", about: "The agent, model and effort a step runs on", origin }),
    create(SettingSchema, { key: "batch_env", value: "HARBOR_KEY", about: "Environment variables a batch passes on besides the usual ones", origin }),
  );
  s.flows = [create(SettingsFlowSchema, { name: "default", steps: ["plan", "judge", "implement", "pr", "review:local", "judge", "cleanup", "pr", "finish"] })];
  const at = (text: string) => text.replaceAll("/home/ann/widgets", "/code/harbor");
  return fromJson(SettingsSchema, JSON.parse(at(JSON.stringify(toJson(SettingsSchema, s)))));
})();

const partsIn = (name: string) => settings.entries.find((e) => e.name === name)?.kind?.each?.parts ?? [];
/** What the daemon says of a flow's steps, of an agent and of a server. */
export const flowSteps = settings.entries.find((e) => e.name === "flows")!.steps;
export const modelParts = partsIn("agents");
export const serverParts = partsIn("services");

/** withheld is a setting as another device reads it. */
export const withheld = [create(SettingSchema, { key: "verify", withheld: true, about: "The commands that check a change", origin: { text: "declared (main)", set: true, layer: "main", file: "project.md" } })];
