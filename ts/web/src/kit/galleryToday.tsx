import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { useState } from "preact/hooks";

import { CardActionKind, CardActionSchema, TaskCardSchema } from "../../../gen/f10/v1/artifacts_pb";
import { BundleMemberSchema, NextSchema, PrRefSchema, ProgressSchema, SignOffSchema } from "../../../gen/f10/v1/board_pb";
import { DayCandidateSchema, DayCarriedSchema, DayMovedSchema, DaySchema, DayTaskSchema, DayTaskState, type Day } from "../../../gen/f10/v1/day_pb";
import { DayGroupSchema, DayWindowSchema } from "../../../gen/f10/v1/events_pb";
import { CheckSchema, FinishPreviewSchema, HeadChecksSchema } from "../../../gen/f10/v1/runs_pb";
import { TaskRefSchema } from "../../../gen/f10/v1/tasks_pb";
import { DayBlocks } from "../today/DayBlocks";
import { DayFinish, type Finishing } from "../today/DayFinish";
import { MergeRail } from "../today/MergeRail";
import { itemsOf, type Size } from "../today/order";
import { ViewOptions } from "../today/ViewOptions";
import { DayBody, type DayActions } from "../views/Day";

const P = "github.com/acme/harbor";
const now = Date.UTC(2026, 11, 29, 6, 35);
const ref = (id: string, title = "") => create(TaskRefSchema, { id, title, url: "https://www.notion.so/acme/harbor" });
const pr = (number: number, checks: string, state = "open") => create(PrRefSchema, { number, checks, state, url: `https://github.com/acme/harbor/pull/${number}` });
const p = (o: MessageInitShape<typeof ProgressSchema>) => create(ProgressSchema, o);
const you = (step: string, move: string, o: MessageInitShape<typeof ProgressSchema> = {}) => p({ step, mover: "person", viewer: true, move, ...o });
const task = (id: string, title: string, o: MessageInitShape<typeof DayTaskSchema>) =>
  create(DayTaskSchema, { task: ref(id, title), state: DayTaskState.PLANNED, additions: 120, deletions: 14, ...o });
const next = (command: string) => create(NextSchema, { command });

const members = [
  create(BundleMemberSchema, { task: ref("HB-198", "Fare editor: one control kit for every field"), progress: p({ step: "reviewed", round: 2, mover: "agent" }), signOff: create(SignOffSchema, { who: "Mara", given: true }) }),
  create(BundleMemberSchema, { task: ref("HB-220", "Fares keep their currency"), progress: p({ step: "built", move: "ships with HB-198" }), signOff: create(SignOffSchema, { who: "You", viewer: true }) }),
];

const today = create(DaySchema, {
  date: "2026-12-29",
  zone: "Europe/Lisbon",
  saved: true,
  editable: true,
  next: "HB-214",
  handOrder: true,
  groups: [
    create(DayGroupSchema, { name: "merge now", reason: "reviewed and green, with nothing to wait for" }),
    create(DayGroupSchema, { name: "read closely", reason: "it touches sign-in" }),
  ],
  tasks: [
    task("HB-201", "Boarding passes load in one request", { state: DayTaskState.FINISHED, pr: pr(370, "", "merged"), landedAt: timestampFromDate(new Date(now - 7200_000)), progress: p({ step: "done" }) }),
    task("HB-214", "Short sign-in links in boarding texts", { pr: pr(381, "green"), progress: you("ready", "sanity check and merge"), next: next("f10 finish HB-214"), group: "read closely", note: "After the deploy, set up the short domain and its certificate, check one text on a real phone, and only then turn the switch on.", additions: 346, deletions: 31 }),
    task("HB-221", "Timetable tab that shows the delays of each sailing", {
      pr: pr(386, "green"),
      progress: you("built", "review it again: 1 commit after the review"),
      next: next("/f10:review HB-221"),
      after: [ref("HB-207", "Mask customer data in the dev database")],
      window: create(DayWindowSchema, { end: timestampFromDate(new Date(now + 25 * 60_000)), zone: "Europe/Lisbon" }),
      must: true,
      alone: true,
    }),
    task("HB-198", "Fare editor: one control kit for every field", {
      pr: pr(360, "red"),
      progress: you("built", "review it", { holds: ["checks-red"] }),
      settle: "/f10:ci HB-198",
      carried: create(DayCarriedSchema, { from: "2026-12-28", reason: "users were on" }),
      group: "read closely",
      note: "Tell support before it ships",
      members,
    }),
    task("HB-230", "A task nobody has started", { progress: you("idea", "start it"), next: next("f10 start HB-230") }),
    task("HB-219", "Reopened tickets keep their first finish date", { pr: pr(384, "pending"), progress: p({ step: "built", mover: "agent", move: "fixing 2 review findings" }), note: "Wait for the migration", noteOutdated: true }),
    task("HB-207", "Mask customer data in the dev database", { pr: pr(379, "green"), progress: p({ step: "reviewed", mover: "person", who: "Mara", move: "approve it" }) }),
    task("HB-216", "Mask crew records in the dev database", { state: DayTaskState.CLOSED, pr: pr(382, "", "closed") }),
  ],
  moved: [create(DayMovedSchema, { task: ref("HB-240", "Crew rosters by port"), to: "2026-12-30", reason: "deploys alone" })],
  candidates: [create(DayCandidateSchema, { task: ref("HB-250", "Rename the port field") })],
  candidatesMore: 11,
});

const finishing = (o: Partial<Finishing>): Finishing => ({ task: "HB-214", card: null, preview: null, looking: false, busy: false, error: null, ...o });
const preview = (o: MessageInitShape<typeof FinishPreviewSchema> = {}) =>
  create(FinishPreviewSchema, { does: "merge", pr: "https://github.com/acme/harbor/pull/381", prNumber: 381, head: "495de050aa", checks: create(HeadChecksSchema, { state: "green" }), ...o });
const card = (...kinds: CardActionKind[]) => create(TaskCardSchema, { after: ref("HB-207", "Mask customer data in the dev database"), pr: pr(381, "green"), actions: kinds.map((kind) => create(CardActionSchema, { kind })) });

const PANELS: [string, Finishing][] = [
  ["reading", finishing({ looking: true })],
  ["ready", finishing({ card: card(CardActionKind.FINISH), preview: preview() })],
  ["sent", finishing({ preview: preview(), busy: true })],
  ["failed checks", finishing({ preview: preview({ checks: create(HeadChecksSchema, { state: "red", failed: [create(CheckSchema, { name: "lint", url: "https://ci.example/lint" }), create(CheckSchema, { name: "test" })] }) }) })],
  ["a person merges", finishing({ card: card(CardActionKind.OPEN_PR) })],
  ["refused", finishing({ error: { reason: "Its head moved since it was shown.", fix: "look again" } })],
];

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
const MOVERS = [you("ready", "merge it"), you("built", "review it"), p({ step: "built", mover: "agent", move: "working on it" }), p({ step: "reviewed", mover: "person", who: "Mara", move: "approve it" }), undefined];

/** A Case is a day for the timeline: a word per task, its size, "!" where it ships alone and "<n" where it lands after task n. */
const CASES: [string, string, number][] = [
  ["one task", "M", 0],
  ["seven", "M M M<1 M M M M<3", 2],
  ["eleven, all sizes", "L S S M S<1 M<1 S !XL M S<9 S", 3],
  ["twenty, sizes not known", Array(20).fill("?").join(" "), 4],
  ["twenty of all sizes", "S S S S S S S M M L XL M<1 S<1 S !L M M<9 S L<17 M", 4],
  ["a chain of twenty", Array.from({ length: 20 }, (_, i) => (i ? `M<${i}` : "M")).join(" "), 0],
  ["twenty large ones", Array(20).fill("L").join(" "), 0],
];

function Timelines() {
  return (
    <>
      {CASES.map(([name, words, done]) => {
        const specs = words.split(" ").map((w) => /^(!?)([A-Z?]+)(?:<(\d+))?$/.exec(w)!);
        const id = (i: number) => `HB-${200 + i}`;
        const d = create(DaySchema, {
          next: id(1),
          tasks: [
            ...Array.from({ length: done }, (_, i) => task(`HB-${100 + i}`, "Landed", { state: DayTaskState.FINISHED })),
            ...specs.map(([, alone, , after], i) =>
              task(id(i + 1), NAMES[i % 10][0], { label: NAMES[i % 10][1], alone: !!alone, after: after ? [ref(id(Number(after)))] : [], progress: MOVERS[Math.floor((i * 5) / specs.length)] }),
            ),
          ],
        });
        const items = itemsOf(d).map((x, i) => (specs[i][2] === "?" ? x : { ...x, size: specs[i][2] as Size, known: true }));
        return (
          <div key={name} data-timeline={name}>
            <h3>Timeline: {name}</h3>
            <MergeRail day={d} project={P} items={items} />
            <br />
            <DayBlocks day={d} project={P} items={items} />
          </div>
        );
      })}
    </>
  );
}

/** Today is the Day's parts with a day that has every kind of task. Its changes stay in the page. */
export function Today() {
  const [day, setDay] = useState<Day>(today);
  const patch = (id: string, o: Partial<(typeof day.tasks)[number]>) => setDay((d) => ({ ...d, tasks: d.tasks.map((t) => (t.task?.id === id ? { ...t, ...o } : t)) }));
  const wait = () => new Promise((r) => setTimeout(r, 400));
  const without = async (id: string) => {
    await wait();
    setDay((d) => ({ ...d, tasks: d.tasks.filter((t) => t.task?.id !== id) }));
  };
  const actions: DayActions = {
    order: async (ids) => {
      setDay((d) => ({ ...d, handOrder: true, tasks: [...d.tasks.filter((t) => !ids.includes(t.task!.id)), ...ids.map((i) => d.tasks.find((t) => t.task!.id === i)!)] }));
      await wait();
    },
    resetOrder: async () => setDay((d) => ({ ...d, handOrder: false })),
    group: async (id, group) => {
      await wait();
      if (group === "no") throw new Error("no is not a group\nfix: name one");
      patch(id, { group });
    },
    note: async (id, note) => patch(id, { note }),
    must: async (id, on) => patch(id, { must: on, yours: on ? ["must"] : [] }),
    remove: without,
    add: wait,
    move: async (id, _reason, _from, _before, to) => {
      await without(id);
      return to || "2026-12-30";
    },
  };
  return (
    <section id="today">
      <h2>Today</h2>
      <ViewOptions timeline list />
      <DayBody day={day} project={P} now={now} actions={actions} work={{ answer: true, finish: true, start: wait, forward: async () => { await wait(); return ""; }, bundle: () => ({ give: wait, needs: wait, add: wait }) }} />
      <h2>Both timelines</h2>
      <Timelines />
      <h2>Confirming a finish</h2>
      {PANELS.map(([name, f]) => (
        <div key={name} data-panel={name}>
          <DayFinish finishing={f} project={P} waits={f.card?.after ? [f.card.after] : []} handoff={f.card ? "/artifact" : undefined} onConfirm={() => {}} onLook={() => {}} onClose={() => {}} />
        </div>
      ))}
    </section>
  );
}
