import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { render } from "preact";
// what the kit's Zag controls load: it turns onChange on a text input into input
import "preact/compat";
import { afterEach, describe, expect, it, vi } from "vitest";

import { BundleMemberSchema, NextSchema, PartSchema, PrRefSchema, ProgressSchema, SignOffSchema } from "../../../gen/f10/v1/board_pb";
import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import { DayCandidateSchema, DayCarriedSchema, DayMovedSchema, DayOutSchema, DaySchema, DayTaskSchema, DayTaskState, type Day } from "../../../gen/f10/v1/day_pb";
import { DayGroupSchema, DayWindowSchema } from "../../../gen/f10/v1/events_pb";
import { TaskRefSchema } from "../../../gen/f10/v1/tasks_pb";
import { P as procs } from "../api";
import { groupRuns, longDate, moved, moveLabel, R_MAX, R_MIN, radius, shortDate, sizeText, WARN_MS, windowLine, windowWarning } from "../day";
import { caller } from "../session";
import { api, dayChanged, openAsks, runs } from "../store";
import { bundleSummary, type BundleActions } from "../task/Bundle";
import { FinishPreviewSchema, FinishResponseSchema, HeadChecksSchema } from "../../../gen/f10/v1/runs_pb";
import { CardActionKind, CardActionSchema, TaskCardSchema } from "../../../gen/f10/v1/artifacts_pb";
import { AskSchema } from "../../../gen/agents/v1/asks_pb";
import { ConnectError } from "@connectrpc/connect";
import { leave, press, settled, type as typeIn } from "../kit/testing";
import { keysNow } from "../shell/keys";
import { offered } from "../today/AddTask";
import { Timeline, TIMELINE_MAX } from "../today/Timeline";
import { countLine, DayBody, DayView, type DayActions, type TaskWork } from "./Day";

const P = "github.com/acme/widgets";

const roots: Element[] = [];

function mount(node: preact.ComponentChild) {
  const root = document.createElement("div");
  document.body.append(root);
  render(node, root);
  roots.push(root);
  return root;
}

const tick = () => new Promise((r) => setTimeout(r));

const ref = (id: string, title = "") => create(TaskRefSchema, { id, title });

// 07:00 in Berlin on the 29th, which is 06:00 UTC
const seven = new Date(Date.UTC(2026, 11, 29, 6, 0));
const before7 = create(DayWindowSchema, { end: timestampFromDate(seven), zone: "Europe/Berlin" });

const task = (id: string, title: string, o: MessageInitShape<typeof DayTaskSchema> = {}) =>
  create(DayTaskSchema, {
    task: ref(id, title),
    pr: create(PrRefSchema, { number: Number(id.slice(3)) + 30, title: `Request for ${title}`, url: `https://example.com/pull/${id}` }),
    group: "merge now",
    state: DayTaskState.PLANNED,
    ...o,
  });

const day = (o: MessageInitShape<typeof DaySchema> = {}): Day =>
  create(DaySchema, {
    date: "2026-12-29",
    zone: "Europe/Berlin",
    saved: true,
    editable: true,
    next: "FT-2",
    groups: [
      create(DayGroupSchema, { name: "merge now", reason: "green and reviewed" }),
      create(DayGroupSchema, { name: "read closely" }),
      create(DayGroupSchema, { name: "deploy alone" }),
      create(DayGroupSchema, { name: "waiting" }),
    ],
    tasks: [
      task("FT-1", "Load the board at once", { state: DayTaskState.FINISHED, additions: 5000, landedAt: timestampFromDate(seven) }),
      task("FT-2", "Three quick repairs", {
        additions: 1,
        after: [ref("FT-1", "Load the board at once"), ref("FT-77", "Elsewhere")],
        window: before7,
        note: "touches billing",
        carried: create(DayCarriedSchema, { from: "2026-12-28", reason: "users are on", stage: "ready", next: "only the merge is left" }),
        stage: "in review",
      }),
      task("FT-3", "A home page per project", { group: "waiting", additions: 300, deletions: 100, after: [ref("FT-2", "Three quick repairs")] }),
      task("FT-4", "Tidy the picker", { state: DayTaskState.CLOSED, group: "read closely" }),
    ],
    moved: [create(DayMovedSchema, { task: ref("FT-5", "Split the store"), to: "2026-12-30", reason: "deploy alone", window: before7 })],
    leftOut: [create(DayOutSchema, { task: ref("FT-7", "Old idea"), reason: "", yours: true })],
    candidates: [
      create(DayCandidateSchema, {
        task: ref("FT-6", "Rename the flag"),
        progress: create(ProgressSchema, { step: "reviewed", mover: "person", who: "ann", move: "fix the red checks", holds: ["checks-red"] }),
      }),
      create(DayCandidateSchema, { task: ref("FT-7", "Old idea"), removed: true, reason: "not this week" }),
    ],
    candidatesMore: 5,
    ...o,
  });

const noop: DayActions = {
  order: async () => {},
  group: async () => {},
  note: async () => {},
  remove: async () => {},
  add: async () => {},
  move: async () => "2026-12-30",
  must: async () => {},
  resetOrder: async () => {},
};

/** mid is noon of the Day, so the page is about today. */
const mid = Date.UTC(2026, 11, 29, 11, 0);
/** mine is a progress whose move is the reader's. */
const mine = (move = "review it", o: MessageInitShape<typeof ProgressSchema> = {}) =>
  create(ProgressSchema, { step: "built", mover: "person", viewer: true, move, ...o });
const agents = (move = "at review") => create(ProgressSchema, { step: "built", mover: "agent", move });
const key = (id: string, name = "act") => document.querySelector<HTMLElement>(`#day-task-${id} [data-key="${name}"]`)!;
const button = (label: string, root: ParentNode = document) => [...root.querySelectorAll("button")].find((b) => b.textContent === label)!;
const rowOf = (id: string) => document.querySelector<HTMLElement>(`.f-row#day-task-${id}`)!;
const linesOf = (id: string) => [...document.querySelectorAll(`#day-task-${id} .f-task > .m > span, #day-task-${id} .lines > span`)].map((l) => l.textContent);

afterEach(() => {
  // unmounted, so a page of one test does not read the Day in the next
  for (const r of roots.splice(0)) render(null, r);
  vi.restoreAllMocks();
  document.body.innerHTML = "";
  caller.value = null;
  openAsks.value = null;
  runs.value = null;
});

describe("the Day's helpers", () => {
  it("sizes a circle by its change, between a floor and a ceiling", () => {
    expect(radius(0)).toBe(R_MIN);
    expect(radius(-5)).toBe(R_MIN);
    expect(radius(1_000_000)).toBe(R_MAX);
    expect(radius(400)).toBeGreaterThan(radius(40));
    // the area, not the radius, follows the size
    const area = (n: number) => radius(n) ** 2 - R_MIN ** 2;
    expect(area(1000) / area(500)).toBeCloseTo(2);
  });

  it("moves a task one place and stops at an end", () => {
    expect(moved(["a", "b", "c"], 1, -1)).toEqual(["b", "a", "c"]);
    expect(moved(["a", "b", "c"], 2, 1)).toEqual(["a", "b", "c"]);
    expect(moved(["a", "b", "c"], 0, -1)).toEqual(["a", "b", "c"]);
  });

  it("prints a window in its own zone and warns before it closes", () => {
    expect(windowLine(create(DayWindowSchema, { start: timestampFromDate(new Date(seven.getTime() - 3600_000)), end: before7.end, zone: "Europe/Berlin" }), 0).text).toBe(
      "Must land between 06:00 and 07:00, Berlin time",
    );

    expect(windowWarning(before7, seven.getTime() - WARN_MS - 60_000)).toBe("");
    expect(windowWarning(before7, seven.getTime() - 25 * 60_000)).toBe("closes in 25 min");
    expect(windowWarning(before7, seven.getTime() + 90 * 60_000)).toBe("closed 1 h 30 min ago");
    expect(windowWarning(create(DayWindowSchema, { start: before7.end }), seven.getTime())).toBe("");
    expect(sizeText(0, 0)).toBe("");
    expect(sizeText(40, 2)).toBe("+40 -2");
  });
});

describe("the Day's timeline", () => {
  it("draws the finished tasks as one filled mark, then a column per open task in order, the next ringed", () => {
    const d = day();
    d.tasks[3].additions = 5000;
    const root = mount(<Timeline day={d} />);
    const cols = [...root.querySelectorAll(".day-col")];
    const dots = cols.map((c) => c.querySelector(".day-dot")!);

    expect(cols.map((c) => c.getAttribute("data-task"))).toEqual([null, "FT-2", "FT-3", "FT-4"]);
    expect(cols[0].textContent).toBe("1 finished");
    expect(cols.map((c) => (c as HTMLElement).style.gridColumn)).toEqual(["1", "2", "3", "4"]);
    expect(dots.map((d) => d.getAttribute("data-state"))).toEqual([null, "planned", "planned", "closed"]);
    expect(dots[0].classList.contains("finished")).toBe(true);

    const rs = dots.map((d) => Number(d.getAttribute("r")));
    expect(rs[3]).toBe(R_MAX);
    expect(rs[1]).toBeGreaterThanOrEqual(R_MIN);
    expect(rs[2]).toBeGreaterThan(rs[1]);

    // one ring, on the next task
    expect(root.querySelectorAll(".day-next").length).toBe(1);
    expect(cols[1].querySelector(".day-next")).not.toBeNull();
    expect(cols[1].textContent).toContain("next");

    // a line per "must land before" among the open tasks, none for one that landed or is outside the Day
    expect([...root.querySelectorAll(".day-arc")].map((a) => a.getAttribute("data-arc"))).toEqual(["1-2"]);

    // the lines stretch over the columns, a unit per column
    expect(root.querySelector(".day-lines")!.getAttribute("viewBox")).toBe("0 0 4 88");
  });

  it("names every task under its circle: its label, else its title, with the whole title on hover", () => {
    const d = day();
    d.tasks[1].label = "quick repairs";
    d.tasks[3].task = ref("FT-4");
    const cols = [...mount(<Timeline day={d} />).querySelectorAll(".day-col")];

    expect(cols.map((c) => c.querySelector(".day-name")!.textContent)).toEqual([
      "1 finished",
      "1quick repairs",
      "2A home page per project",
      "3FT-4",
    ]);
    expect(cols[1].getAttribute("title")).toBe("Three quick repairs · +1 -0 lines · planned");
    expect(cols[1].getAttribute("href")).toBe("#day-task-FT-2");
    expect(new Set(cols.map((c) => c.querySelector(".day-name")!.textContent)).size).toBe(4);
  });

  it("names each group above the tasks it spans, a band per run", () => {
    expect(groupRuns(["a", "a", "b", "", "a"])).toEqual([
      { name: "a", start: 0, length: 2 },
      { name: "b", start: 2, length: 1 },
      { name: "a", start: 4, length: 1 },
    ]);

    const bands = [...mount(<Timeline day={day()} />).querySelectorAll(".day-band")];
    expect(bands.map((b) => [b.textContent, b.getAttribute("data-band")])).toEqual([
      ["merge now", "1-1"],
      ["waiting", "2-2"],
      ["read closely", "3-3"],
    ]);
    expect(bands[0].classList.contains("g0")).toBe(true);
    expect((bands[0] as HTMLElement).style.gridColumn).toBe("2 / span 1");
    expect(bands[0].getAttribute("title")).toBe("merge now: green and reviewed");
  });

  it("gives nine finished tasks one mark that opens their cards, and names each group once", () => {
    const groups = ["merge now", "read closely"];
    const d = day({
      tasks: [
        ...Array.from({ length: 9 }, (_, i) => task(`FT-${900 + i}`, `Done ${i}`, { state: DayTaskState.FINISHED, group: groups[i % 2] })),
        // a hand order splits "merge now"
        task("FT-2", "One", { group: "merge now" }),
        task("FT-3", "Two", { group: "waiting" }),
        task("FT-4", "Three", { group: "merge now" }),
      ],
    });
    const root = mount(<DayBody day={d} project={P} now={0} />);
    const cols = [...root.querySelectorAll(".day-col")] as HTMLElement[];

    expect(cols.length).toBe(4);
    expect([...root.querySelectorAll(".day-band")].map((b) => b.textContent)).toEqual(["merge now", "waiting", ""]);

    const fold = root.querySelector("#day-finished") as HTMLDetailsElement;
    expect(fold.open).toBe(false);
    cols[0].click();
    expect(fold.open).toBe(true);
  });

  it("says once which planned tasks are a teammate's", () => {
    const teammates = [
      { task: ref("FT-8", "Rework the queue"), who: "Ben Kay" },
      { task: ref("FT-9", "Tidy the logs"), who: "Cat Moe" },
    ];
    const line = mount(<DayBody day={day({ teammates })} project={P} now={0} />).querySelectorAll("[data-teammates]");
    expect(line.length).toBe(1);
    expect(line[0].textContent).toContain("Rework the queue");
    expect(line[0].textContent).toContain("Cat Moe");
    expect(mount(<DayBody day={day()} project={P} now={0} />).querySelector("[data-teammates]")).toBeNull();
  });

  it("gives three groups a colour and names every group", () => {
    const root = mount(<Timeline day={day()} />);
    const dots = [...root.querySelectorAll(".day-dot")];
    expect(dots[1].classList.contains("g0")).toBe(true);
    expect(dots[3].classList.contains("g1")).toBe(true);
    // the fourth group shares the neutral colour
    expect(dots[2].classList.contains("gx")).toBe(true);
    expect([...root.querySelectorAll(".day-legend strong")].map((s) => s.textContent)).toEqual(["merge now", "read closely", "deploy alone", "waiting"]);
  });

  it("fits twelve tasks with a column each, and past that says how many more there are", () => {
    const many = (open: number, done = 0) =>
      day({
        next: "",
        tasks: [
          ...Array.from({ length: done }, (_, i) => task(`FT-${900 + i}`, `Done ${i}`, { state: DayTaskState.FINISHED })),
          ...Array.from({ length: open }, (_, i) => task(`FT-${100 + i}`, `Open ${i}`)),
        ],
      });
    const cols = (d: Day) => [...mount(<Timeline day={d} />).querySelectorAll(".day-col")];
    const last = (d: Day) => cols(d).at(-1)!;

    const twelve = cols(many(TIMELINE_MAX));
    expect(twelve.length).toBe(12);
    expect(twelve.every((c) => c.getAttribute("data-task"))).toBe(true);

    // one more than fits: eleven tasks and the count of the two not drawn
    const thirteen = many(TIMELINE_MAX + 1);
    expect(cols(thirteen).length).toBe(12);
    expect(last(thirteen).getAttribute("data-col")).toBe("more");
    expect(last(thirteen).textContent).toBe("+2 more");
    expect(mount(<Timeline day={thirteen} />).querySelector(".day-track")!.getAttribute("style")).toContain("12");

    // the finished ones give their columns up first, as one mark with their count
    const folded = cols(many(10, 4));
    expect(folded.length).toBe(11);
    expect(folded[0].getAttribute("data-col")).toBe("done");
    expect(folded[0].textContent).toBe("4 finished");
    expect(folded.slice(1).every((c) => c.getAttribute("data-task"))).toBe(true);

    // the groups' reasons are listed under the track, not in it
    const root = mount(<Timeline day={thirteen} />);
    expect(root.querySelector(".day-track .day-legend")).toBeNull();
    expect(root.querySelector(".day-timeline > .day-legend")).not.toBeNull();
  });

  it("draws nothing for an empty Day", () => {
    expect(mount(<Timeline day={day({ tasks: [] })} />).querySelector(".day-timeline")).toBeNull();
  });
});

describe("the words of the Day", () => {
  it("writes a date, a window with its zone, and where a move goes", () => {
    expect(longDate("2026-12-29")).toBe("Tuesday, 29 December");
    expect(longDate("2027-01-04", "2026-12-29")).toBe("Monday, 4 January 2027");
    expect(shortDate("2026-12-28")).toBe("28 Dec");
    expect(windowLine(before7, seven.getTime() - 25 * 60_000)).toEqual({ text: "Closes in 25 min: must land before 07:00, Berlin time", warn: true });
    expect(windowLine(before7, 0)).toEqual({ text: "Must land before 07:00, Berlin time", warn: false });
    expect(windowLine(before7, seven.getTime() + 10 * 60_000).text).toContain("Closed 10 min ago");
    expect(windowLine(undefined, 0).text).toBe("");
    // a Tuesday, a Friday, and a later day's page
    expect(moveLabel("2026-12-29", "2026-12-29")).toBe("Move to tomorrow");
    expect(moveLabel("2027-01-01", "2027-01-01")).toBe("Move to the next working day");
    expect(moveLabel("2026-12-30", "2026-12-29")).toBe("Move to the next working day");
  });

  it("counts whose move the open tasks are, in one sentence", () => {
    const t = (progress?: ReturnType<typeof mine>, state = DayTaskState.PLANNED) => task("FT-1", "x", { progress, state });
    const waits = create(ProgressSchema, { step: "built", mover: "blocked" });
    expect(countLine([t(mine()), t(mine()), t(agents()), t(waits), t(waits), t(mine(), DayTaskState.FINISHED)])).toBe(
      "2 tasks need you, 1 is with an agent, 2 wait on others.",
    );
    expect(countLine([t(mine())])).toBe("1 task needs you.");
    expect(countLine([t(agents()), t()])).toBe("Nothing needs you, 1 is with an agent, 1 has no known move.");
    expect(countLine([t(mine(), DayTaskState.FINISHED)])).toBe("");
  });
});

describe("the task on your move", () => {
  const two = (o: MessageInitShape<typeof DaySchema> = {}) =>
    day({
      tasks: [
        task("FT-2", "Three quick repairs", { progress: agents(), additions: 1 }),
        task("FT-3", "A home page per project", { progress: mine(), group: "merge now", note: "touches billing", additions: 300, deletions: 100 }),
        task("FT-4", "Tidy the picker", { progress: mine(), group: "read closely" }),
      ],
      ...o,
    });

  it("is the first on the reader's move, with its reason, its note and its size, and the rest is listed by move", () => {
    const root = mount(<DayBody day={two()} project={P} now={mid} actions={noop} work={{}} />);
    const panel = root.querySelector(".f-next")!;
    expect(panel.id).toBe("day-task-FT-3");
    expect(panel.querySelector(".tab")!.textContent).toBe("Your move");
    expect(panel.querySelector("h2")!.textContent).toBe("A home page per project");
    expect(panel.textContent).toContain("Review it");
    expect(panel.textContent).toContain("Green and reviewed");
    expect(panel.textContent).toContain("touches billing");
    expect(panel.textContent).toContain("+300 -100 lines");
    expect(button("Move to tomorrow", panel)).toBeDefined();

    expect(root.querySelector("#day-cards h2")!.textContent).toBe("The rest of today");
    expect([...root.querySelectorAll(".f-group")].map((g) => [g.getAttribute("data-side"), ...[...g.querySelectorAll(".f-row")].map((r) => r.getAttribute("data-task"))])).toEqual([
      ["you", "FT-4"],
      ["agent", "FT-2"],
    ]);
  });

  it("is called next when the Day's order says so too", () => {
    mount(<DayBody day={two({ next: "FT-3" })} project={P} now={mid} />);
    expect(document.querySelector(".tab")!.textContent).toBe("Next: your move");
  });

  it("is not drawn when no move is yours, nor on a past day", () => {
    const root = mount(<DayBody day={two({ tasks: [two().tasks[0]] })} project={P} now={mid} actions={noop} />);
    expect(root.querySelector(".f-next")).toBeNull();
    expect(root.querySelector("#day-cards h2")!.textContent).toBe("Today's tasks");
    expect(mount(<DayBody day={two({ editable: false })} project={P} now={mid} />).querySelector(".f-next")).toBeNull();
  });

  it("counts a move that names nobody as the reader's", () => {
    mount(<DayBody day={two({ tasks: [task("FT-5", "Unassigned", { progress: mine("start it", { viewer: false }) })] })} project={P} now={mid} />);
    expect(document.querySelector(".f-next")!.id).toBe("day-task-FT-5");
  });

  it("goes to the next working day with one key, and says where it went", async () => {
    const move = vi.fn(async () => "2026-12-30");
    mount(<DayBody day={two()} project={P} now={mid} actions={{ ...noop, move }} work={{}} />);
    button("Move to tomorrow").click();
    await settled();
    expect(move.mock.calls).toEqual([["FT-3", "", "", ""]]);
    expect(document.querySelector(".said")!.textContent).toContain("is moved to Wednesday, 30 December.");
    expect(document.activeElement).toBe(document.querySelector(".said"));
  });
});

describe("a task's row", () => {
  it("says what it waits for, its window, where it came from, its note and its marks", () => {
    const d = day();
    Object.assign(d.tasks[1], { must: true, alone: true, takenOver: true, group: "read closely" });
    mount(<DayBody day={d} project={P} now={seven.getTime() - 25 * 60_000} />);
    // what it waited for in the Day has landed, and the one outside it has not
    expect(linesOf("FT-2")).toEqual([
      "After FT-77 Elsewhere",
      "Closes in 25 min: must land before 07:00, Berlin time",
      "Must be done today. Deploys alone. Taken over from a teammate",
      "In review",
      "Moved from 28 Dec: users are on (then ready, only the merge is left)",
      "Read closely. touches billing",
    ]);
    expect(rowOf("FT-2").querySelector(".f-warn")!.textContent).toContain("Closes in 25 min");
    // a group the facts give is what the list says already
    expect(linesOf("FT-3")).toEqual(["After FT-2 Three quick repairs"]);
    expect(linesOf("FT-4")[0]).toBe("Its request was closed without a merge");
  });

  it("leaves out a task its move names, and tells its earlier parts, what is left and a guess", () => {
    const progress = create(ProgressSchema, { step: "reviewed", guessed: true, mover: "blocked", move: "waiting on FT-9", part: 2, parts: [create(PartSchema, { number: 7, url: "https://example.com/pull/7" })], left: "the docs" });
    mount(<DayBody day={day({ tasks: [task("FT-2", "x", { progress, after: [ref("FT-9")] })] })} project={P} now={mid} />);
    const said = linesOf("FT-2").join("|");
    expect(said).not.toContain("After");
    expect(said).toContain("Commits after the review are not counted here.");
    expect(said).toContain("Merged before: PR #7");
    expect(said).toContain("Left: the docs");
  });

  it("folds a note that is no longer true", () => {
    const d = day();
    d.tasks[1].noteOutdated = true;
    mount(<DayBody day={d} project={P} now={0} />);
    const fold = rowOf("FT-2").querySelector("details")!;
    expect(fold.open).toBe(false);
    expect(fold.querySelector("s")!.textContent).toBe("touches billing");
    expect(linesOf("FT-2").join()).not.toContain("billing");
  });
});

describe("the rest of the page", () => {
  it("folds what merged, and lists what was put off and the way to the candidates", () => {
    const root = mount(<DayBody day={day()} project={P} now={mid} />);
    const fold = root.querySelector("#day-finished") as HTMLDetailsElement;
    expect(fold.open).toBe(false);
    expect(fold.querySelector("summary")!.textContent).toBe("1 merged today");
    expect(fold.querySelector(".f-row")!.id).toBe("day-task-FT-1");
    expect(fold.textContent).toContain("Merged 5 h ago");

    const moved = root.querySelector('[data-block="moved"]')!;
    expect(moved.querySelector("h2")!.textContent).toBe("Moved off today");
    expect(moved.textContent).toContain("Split the store");
    expect(moved.textContent).toContain("To 30 Dec: deploy alone. Must land before 07:00, Berlin time");
    expect(moved.querySelector("a[href*='/day?']")!.getAttribute("href")).toContain("d=2026-12-30");

    // one listed, one sent back by the person, five more
    const pool = root.querySelector('[data-block="candidates"]')!;
    expect(pool.textContent).toBe("6 candidates could join today.");
    expect(pool.querySelector('a[href^="/candidates"]')).not.toBeNull();
    expect(root.textContent).not.toContain("Left out");
  });

  it("is read-only with no actions, and says what to run for a date with no plan", () => {
    const root = mount(<DayBody day={day({ editable: false })} project={P} now={0} />);
    expect(root.querySelector("button")).toBeNull();
    expect(root.querySelector(".f-btn")).toBeNull();

    const fresh = mount(<DayBody day={day({ saved: false, tasks: [day().tasks[1]], moved: [], leftOut: [] })} project={P} now={0} />);
    expect(fresh.textContent).toContain("No plan is saved for this day. These tasks were moved to it.");
    const none = mount(<DayBody day={day({ saved: false, tasks: [] })} project={P} now={0} />);
    expect(none.querySelector(".f-empty")!.textContent).toContain("Run /f10:dashboard");
    expect(mount(<DayBody day={day({ tasks: [] })} project={P} now={mid} />).querySelector(".f-empty")!.textContent).toContain("Nothing is planned for today");
    expect(mount(<DayBody day={day({ tasks: [day().tasks[0]] })} project={P} now={mid} />).querySelector(".f-empty")!.textContent).toContain(
      "Everything planned for today is merged",
    );
  });

  it("shows no task id or request number outside a reference", () => {
    const root = mount(<DayBody day={day()} project={P} now={mid} actions={noop} work={{ forward: async () => "" }} />);
    const copy = root.cloneNode(true) as Element;
    copy.querySelectorAll("[data-ref]").forEach((e) => e.remove());
    expect(copy.textContent).not.toMatch(/\b[A-Z]+-\d+\b/);
    expect(copy.textContent).not.toMatch(/#\d+/);
  });

  it("offers the candidates, what the ledger found, and text that is an id of neither", () => {
    const d = day();
    expect(offered(d, [], "").map((s) => [s.id, s.why])).toEqual([
      ["FT-6", "Reviewed"],
      ["FT-7", "You sent it back: not this week"],
    ]);
    // the id that was typed is first, which is what Enter takes
    expect(offered(d, [ref("FT-40", "Found"), ref("ft-6", "Again")], "ft-40").map((s) => s.id)).toEqual(["FT-40", "FT-6", "FT-7"]);
    expect(offered(d, [ref("FT-990", "Longer")], " FT-99 ")[0]).toMatchObject({ id: "FT-99", title: "Add it by its id" });
    expect(offered(d, [], "ft-7")[0]).toMatchObject({ id: "FT-7", title: "Old idea" });
    expect(offered(d, [], "#12")[0].id).toBe("#12");
    expect(offered(d, [], "sort the list").length).toBe(2);
  });
});

describe("a task's key in the page", () => {
  const ready = (id = "FT-2", o: MessageInitShape<typeof DayTaskSchema> = {}) =>
    task(id, `Task ${id}`, {
      pr: create(PrRefSchema, { number: 34, url: "https://example.com/pull/34", state: "open", checks: "green" }),
      progress: mine("sanity check and merge", { step: "ready" }),
      next: create(NextSchema, { command: `f10 finish ${id}` }),
      ...o,
    });
  const card = (kind = CardActionKind.FINISH) =>
    create(TaskCardSchema, { task: ref("FT-2"), pr: create(PrRefSchema, { url: "https://example.com/pull/34" }), actions: kind ? [create(CardActionSchema, { kind })] : [] });
  const preview = create(FinishResponseSchema, {
    preview: create(FinishPreviewSchema, { does: "merge", pr: "https://example.com/pull/34", prNumber: 34, head: "h3adh3adh3ad", checks: create(HeadChecksSchema, { state: "green" }) }),
  });
  const mocks = (kind?: CardActionKind) => {
    vi.spyOn(api.runs, "getRunStatus").mockResolvedValue({ runs: [] } as never);
    vi.spyOn(api.artifacts, "getTaskCard").mockResolvedValue({ card: card(kind) } as never);
    return vi.spyOn(api.runs, "finish").mockResolvedValue(preview);
  };
  const can: TaskWork = { finish: true, answer: true };

  it("sends the agent its command once, and says so until the move changes", async () => {
    const forward = vi.fn(async () => "");
    const d = day({ tasks: [task("FT-2", "Three quick repairs", { progress: mine(), settle: "/f10:catchup" }), task("FT-3", "b", { progress: mine() })] });
    const root = mount(<DayBody day={d} project={P} now={mid} work={{ forward }} />);
    key("FT-2").click();
    key("FT-2").click();
    await settled();
    expect(forward.mock.calls).toEqual([["FT-2", "/f10:catchup"]]);
    expect(key("FT-2")).toBeNull();
    expect(document.activeElement).toBe(key("FT-2", "sent"));

    // the same move read again changes nothing, and another one brings a key
    render(<DayBody day={{ ...d }} project={P} now={mid} work={{ forward }} />, root);
    await settled();
    expect(key("FT-2", "sent").textContent).toBe("Sent to the agent");
    d.tasks[0].settle = "/f10:ci FT-2";
    render(<DayBody day={{ ...d }} project={P} now={mid} work={{ forward }} />, root);
    await settled();
    expect(key("FT-2", "sent")).toBeNull();
    expect(key("FT-2").textContent).toBe("Let agent fix it");
  });

  it("says under the key why a command was refused", async () => {
    const forward = vi.fn(async () => {
      throw new ConnectError("FT-2 has no worktree\nfix: start it");
    });
    mount(<DayBody day={day({ tasks: [task("FT-2", "a", { progress: mine(), settle: "/f10:catchup" })] })} project={P} now={mid} work={{ forward }} />);
    key("FT-2").click();
    await settled();
    const said = document.querySelector('#day-task-FT-2 [role="alert"]')!.textContent;
    expect(said).toContain("FT-2 has no worktree");
    expect(said).toContain("Fix: start it");
    expect(key("FT-2")).not.toBeNull();
  });

  it("is Answer for an ask of this project, and nothing for one of another", () => {
    const ask = (main: string) => create(AskSchema, { id: main, labels: { task: "ft-2", main } });
    const d = day({ tasks: [ready("FT-2", { progress: mine("answer the question"), settle: "/f10:catchup" })] });
    openAsks.value = [ask("/code/gadgets")];
    mount(<DayBody day={d} project={P} now={mid} work={{ ...can, forward: async () => "" }} />);
    expect(key("FT-2")).toBeNull();
    openAsks.value = [ask("/code/widgets.FT-2-slug")];
    const root = mount(<DayBody day={d} project={P} now={mid} work={can} />);
    const answer = root.querySelector<HTMLAnchorElement>('[data-key="act"]')!;
    expect(answer.textContent).toBe("Answer");
    expect(answer.getAttribute("href")).toContain("/task?");
  });

  it("merges only after the request and its head were shown, and M never confirms", async () => {
    const finish = mocks();
    const finished = vi.fn();
    mount(<DayBody day={day({ tasks: [ready()] })} project={P} now={mid} work={can} onFinished={finished} />);
    await settled();
    keysNow().find((k) => k.key === "M")!.run();
    await settled();
    expect(finish.mock.calls.map((c) => c[0])).toEqual([{ project: P, task: "FT-2", preview: true }]);
    const panel = document.querySelector<HTMLElement>(".f-finish")!;
    expect(document.activeElement).toBe(panel);
    expect(panel.textContent).toContain("at h3adh3a");
    expect(keysNow().some((k) => k.key === "M")).toBe(false);

    await press("Escape");
    expect(document.querySelector(".f-finish")).toBeNull();
    expect(document.activeElement).toBe(key("FT-2"));

    key("FT-2").click();
    await settled();
    finish.mockResolvedValueOnce(create(FinishResponseSchema, { commit: "m3rgem3rge" }));
    button("Confirm and merge").click();
    await settled();
    expect(finish.mock.calls.at(-1)![0]).toEqual({ project: P, task: "FT-2", confirmHead: "h3adh3adh3ad" });
    expect(document.querySelector(".said")!.textContent).toContain("Merged as m3rgem3.");
    expect(finished).toHaveBeenCalledTimes(1);
    // it offers nothing more until the Day says that it landed
    expect(document.querySelector("[data-key]")).toBeNull();
  });

  it("keeps the task under its confirmation, whatever comes first meanwhile", async () => {
    mocks();
    const d = day({ tasks: [ready("FT-2"), ready("FT-3")] });
    const root = mount(<DayBody day={d} project={P} now={mid} work={can} />);
    key("FT-2").click();
    await settled();
    render(<DayBody day={{ ...d, tasks: [d.tasks[1], { ...d.tasks[0], progress: agents() }] }} project={P} now={mid} work={can} />, root);
    await settled();
    expect(document.querySelector(".f-next")!.id).toBe("day-task-FT-2");
    expect(document.querySelector(".f-next .f-finish")).not.toBeNull();
    button("Cancel").click();
    await settled();
    expect(document.querySelector(".f-next")!.id).toBe("day-task-FT-3");
  });

  it("looks again in place after a refusal, and confirms at the head it then shows", async () => {
    const finish = mocks();
    mount(<DayBody day={day({ tasks: [ready()] })} project={P} now={mid} work={can} />);
    key("FT-2").click();
    await settled();
    finish.mockRejectedValueOnce(new ConnectError("the head moved\nfix: look again"));
    button("Confirm and merge").click();
    await settled();
    expect(document.querySelector('.f-finish [role="alert"]')!.textContent).toContain("the head moved");

    finish.mockResolvedValueOnce(create(FinishResponseSchema, { preview: { ...preview.preview!, head: "n3wn3wn3w" } }));
    button("Look again").click();
    await settled();
    expect(document.querySelector('.f-finish [role="alert"]')).toBeNull();
    expect(document.querySelector(".f-finish")!.textContent).toContain("at n3wn3wn");
    button("Confirm and merge").click();
    await settled();
    expect(finish.mock.calls.at(-1)![0]).toMatchObject({ confirmHead: "n3wn3wn3w" });
  });

  it("edits the task as it is now beside its open confirmation", async () => {
    mocks();
    const d = day({ tasks: [ready("FT-2", { note: "old" })] });
    const root = mount(<DayBody day={d} project={P} now={mid} actions={noop} work={can} />);
    key("FT-2").click();
    await settled();
    key("FT-2", "edit").click();
    await settled();
    render(<DayBody day={{ ...d, tasks: [{ ...d.tasks[0], note: "new note", must: true, yours: ["must"] }] }} project={P} now={mid} actions={noop} work={can} />, root);
    await settled();
    expect(document.querySelectorAll<HTMLInputElement>(".f-edit > .cols input")[1].value).toBe("new note");
    expect(document.querySelector<HTMLInputElement>('.f-edit input[type="checkbox"]')!.checked).toBe(true);
    expect(document.querySelector(".f-finish")).not.toBeNull();
  });

  it("shows the refusal of a finish that merged and took its row away", async () => {
    const finish = mocks();
    const d = day({ tasks: [ready("FT-3"), ready("FT-2")] });
    const root = mount(<DayBody day={d} project={P} now={mid} work={can} />);
    key("FT-2").click();
    await settled();
    let refuse = (_: Error) => {};
    finish.mockImplementationOnce((() => new Promise((_, no) => (refuse = no))) as never);
    button("Confirm and merge").click();
    await settled();
    const landed = { ...d, tasks: [d.tasks[0], { ...d.tasks[1], state: DayTaskState.FINISHED }] };
    render(<DayBody day={landed} project={P} now={mid} work={can} />, root);
    await settled();
    // it stands where it was while the call runs, and cannot be sent twice
    expect(rowOf("FT-2").querySelector('.f-finish [aria-busy="true"]')).not.toBeNull();
    button("Finishing…").click();
    expect(finish).toHaveBeenCalledTimes(2);

    refuse(new ConnectError("merged, but its remote branch is still there\nfix: delete it"));
    await settled();
    expect(document.querySelector(".f-finish")).toBeNull();
    expect(document.querySelector("#day-finished #day-task-FT-2")).not.toBeNull();
    expect(document.querySelector('.f-day > [role="alert"]')!.textContent).toContain("its remote branch is still there");
  });

  it("links the request where only a person merges, and offers no M", async () => {
    mocks(CardActionKind.OPEN_PR);
    mount(<DayBody day={day({ tasks: [ready("FT-2"), ready("FT-3")] })} project={P} now={mid} work={can} />);
    await settled();
    expect(key("FT-2").textContent).toContain("Open PR to merge it");
    expect(key("FT-2").getAttribute("href")).toBe("https://example.com/pull/34");
    expect(keysNow().some((k) => k.key === "M")).toBe(false);
    // a row says it once it is asked
    key("FT-3").click();
    await settled();
    expect(document.querySelector(".f-finish")!.textContent).toContain("Only a person merges in this project");
    expect(button("Confirm and merge")).toBeUndefined();
  });

  it("offers no confirmation where the card offers neither, and no M for a finish that merges nothing", async () => {
    const finish = mocks(CardActionKind.UNSPECIFIED);
    mount(<DayBody day={day({ tasks: [ready("FT-2", { pr: undefined })] })} project={P} now={mid} work={can} />);
    await settled();
    expect(key("FT-2").textContent).toBe("Finish");
    expect(keysNow().some((k) => k.key === "M")).toBe(false);
    key("FT-2").click();
    await settled();
    expect(document.querySelector(".f-finish")!.textContent).toContain("Finish it from a terminal.");
    expect(finish).not.toHaveBeenCalled();
  });
});

describe("changing the Day", () => {
  const editable = () => day({ handOrder: true, tasks: day().tasks.map((t) => (t.task?.id === "FT-3" ? { ...t, progress: mine() } : t)) });

  it("calls one action per change", async () => {
    const calls: unknown[][] = [];
    const rec =
      (name: string) =>
      async (...args: unknown[]) => {
        calls.push([name, ...args]);
        return "2027-01-04";
      };
    const actions = Object.fromEntries(Object.keys(noop).map((k) => [k, rec(k)])) as unknown as DayActions;
    mount(<DayBody day={editable()} project={P} now={mid} actions={actions} work={{}} />);

    // a finished or closed task takes no change, and the panel's does
    expect(key("FT-1", "edit")).toBeNull();
    expect(key("FT-4", "edit")).toBeNull();
    expect(key("FT-3", "edit")).not.toBeNull();
    button("Order by what is closest to done").click();
    await settled();

    key("FT-2", "edit").click();
    await settled();
    const edit = rowOf("FT-2").querySelector<HTMLElement>(".f-edit")!;
    // the place is among the open tasks, wherever the list draws them
    expect(edit.textContent).toContain("Place 1 of 3");
    expect(button("Earlier").disabled).toBe(true);
    button("Later").click();
    await settled();
    const must = edit.querySelector<HTMLInputElement>('input[type="checkbox"]')!;
    must.click();
    await settled();

    const field = (name: string) => edit.querySelector<HTMLInputElement>(`form[data-form="move"] [name="${name}"]`)!;
    await typeIn(field("reason"), "users are on");
    await typeIn(field("before"), "07:00");
    // no earlier day can be chosen, and a day typed is sent with Enter
    await typeIn(field("to"), "2027-01-04");
    await press("Enter");
    field("to").form!.requestSubmit();
    await settled();
    // the task has left, so its edit is closed
    expect(document.querySelector(".f-edit")).toBeNull();

    key("FT-2", "edit").click();
    await settled();
    button("Back to candidates").click();
    await settled();
    await typeIn(document.querySelector<HTMLInputElement>('form[data-form="back"] input')!, "not today");
    button("Send it back").click();
    await settled();

    expect(calls).toEqual([
      ["resetOrder"],
      ["order", ["FT-3", "FT-2", "FT-4"]],
      ["must", "FT-2", true],
      ["move", "FT-2", "users are on", "", "07:00", "2027-01-04"],
      ["remove", "FT-2", "not today"],
    ]);
  });

  it("saves the group and the note on leaving the field, not on each keystroke", async () => {
    const group = vi.fn(async () => {});
    const note = vi.fn(async () => {});
    mount(<DayBody day={editable()} project={P} now={mid} actions={{ ...noop, group, note }} />);
    key("FT-2", "edit").click();
    await settled();
    const [g, n] = [...document.querySelectorAll<HTMLInputElement>(".f-edit > .cols input")];
    for (const [el, saved] of [
      [g, group],
      [n, note],
    ] as const) {
      await typeIn(el, "late");
      expect(saved).not.toHaveBeenCalled();
      await leave(el);
      expect(saved.mock.calls).toEqual([["FT-2", "late"]]);
    }
    // an empty group is no choice, and an empty note clears it
    await typeIn(g, "");
    await leave(g);
    expect(group).toHaveBeenCalledTimes(1);
    expect(g.value).toBe("merge now");
    await typeIn(n, "");
    await leave(n);
    expect(note.mock.calls.at(-1)).toEqual(["FT-2", ""]);
  });

  it("saves the newest text when a field is changed again while its save runs", async () => {
    const answers: (() => void)[] = [];
    const note = vi.fn(() => new Promise<void>((r) => answers.push(r)));
    mount(<DayBody day={editable()} project={P} now={mid} actions={{ ...noop, note }} />);
    key("FT-2", "edit").click();
    await settled();
    const field = () => document.querySelectorAll<HTMLInputElement>(".f-edit > .cols input")[1];
    await typeIn(field(), "wait");
    await leave(field());
    await typeIn(field(), "wait for the deploy");
    answers[0]();
    await settled();
    // the first answer leaves what is being typed alone
    expect(field().value).toBe("wait for the deploy");
    await leave(field());
    // and back to the text from before, while that save runs
    await typeIn(field(), "touches billing");
    await leave(field());
    expect(note).toHaveBeenCalledTimes(2);
    answers[1]();
    await settled();
    expect(note.mock.calls).toEqual([
      ["FT-2", "wait"],
      ["FT-2", "wait for the deploy"],
      ["FT-2", "touches billing"],
    ]);
  });

  it("opens one edit at a time, and Escape closes it, saves the field and gives the focus back", async () => {
    const note = vi.fn(async () => {});
    mount(<DayBody day={editable()} project={P} now={mid} actions={{ ...noop, note }} />);
    key("FT-3", "edit").click();
    await settled();
    key("FT-2", "edit").click();
    await settled();
    expect(document.querySelectorAll(".f-edit").length).toBe(1);
    expect(key("FT-2", "edit").getAttribute("aria-expanded")).toBe("true");
    await typeIn(document.querySelectorAll<HTMLInputElement>(".f-edit > .cols input")[1], "tell support");
    await press("Escape");
    expect(document.querySelector(".f-edit")).toBeNull();
    expect(note.mock.calls).toEqual([["FT-2", "tell support"]]);
    expect(document.activeElement).toBe(key("FT-2", "edit"));
  });

  it("closes only the calendar with Escape while it is open", async () => {
    mount(<DayBody day={editable()} project={P} now={mid} actions={noop} />);
    key("FT-2", "edit").click();
    await settled();
    document.querySelector<HTMLElement>('.f-edit [aria-label="Pick a day for Day"]')!.click();
    await settled(120);
    expect(document.querySelector('.f-cal[data-state="open"]')).not.toBeNull();
    await press("Escape");
    await settled(120);
    expect(document.querySelector('.f-cal[data-state="open"]')).toBeNull();
    expect(document.querySelector(".f-edit")).not.toBeNull();
  });

  it("keeps what is typed, and the task's place, over a live update", async () => {
    const d = editable();
    const root = mount(<DayBody day={d} project={P} now={mid} actions={noop} />);
    key("FT-2", "edit").click();
    await settled();
    await typeIn(document.querySelector<HTMLInputElement>('form[data-form="move"] [name="reason"]')!, "users are on");
    const now = { ...d, tasks: d.tasks.map((t) => (t.task?.id === "FT-2" ? { ...t, progress: mine() } : t)) };
    render(<DayBody day={now} project={P} now={mid} actions={noop} />, root);
    await settled();
    expect(document.querySelector<HTMLInputElement>('form[data-form="move"] [name="reason"]')!.value).toBe("users are on");
    expect(document.activeElement).toBe(document.querySelector('form[data-form="move"] [name="reason"]'));
    expect(rowOf("FT-2")).not.toBeNull();
    // closed, it is the first on the reader's move
    button("Close").click();
    await settled();
    expect(document.querySelector(".f-next")!.id).toBe("day-task-FT-2");
  });

  it("says in the edit why a change was refused, and on the page once the edit is closed", async () => {
    const note = vi.fn(async () => {
      throw new Error("the Day is past");
    });
    mount(<DayBody day={editable()} project={P} now={mid} actions={{ ...noop, note, move: undefined }} />);
    key("FT-2", "edit").click();
    await settled();
    // no way to put a task off where that is not allowed
    expect(document.querySelector('form[data-form="move"]')).toBeNull();
    const field = document.querySelectorAll<HTMLInputElement>(".f-edit > .cols input")[1];
    await typeIn(field, "late");
    await leave(field);
    expect(document.querySelector('.f-edit [role="alert"]')!.textContent).toContain("the Day is past");
    expect(field.value).toBe("late");
    button("Close").click();
    await settled();
    expect(document.querySelector('.f-day > [role="alert"]')!.textContent).toContain("the Day is past");
  });

  const open = async (d: Day, procedures?: string[]) => {
    caller.value = create(CallerSchema, procedures ? { procedures } : { local: true });
    vi.spyOn(api.day, "getPick").mockResolvedValue({} as never);
    vi.spyOn(api.artifacts, "getTaskCard").mockResolvedValue({} as never);
    vi.spyOn(api.runs, "getRunStatus").mockResolvedValue({ runs: [] } as never);
    const getDay = vi.spyOn(api.day, "getDay").mockResolvedValue({ day: d } as never);
    const root = mount(<DayView project={P} date="2026-12-29" />);
    await settled();
    return { root, getDay };
  };

  it("draws a reorder at once and puts it back when it is refused", async () => {
    const waits = create(ProgressSchema, { step: "built", mover: "blocked" });
    await open(day({ tasks: ["FT-2", "FT-3", "FT-4"].map((i) => task(i, i, { progress: waits })) }));
    let refuse = (_: Error) => {};
    const editDay = vi.spyOn(api.day, "editDay").mockImplementation((() => new Promise((_, no) => (refuse = no))) as never);
    const ids = () => [...document.querySelectorAll("#day-cards .f-row")].map((r) => r.getAttribute("data-task"));

    key("FT-3", "edit").click();
    await settled();
    button("Earlier").focus();
    button("Earlier").click();
    button("Earlier").click();
    await settled();
    expect(editDay).toHaveBeenCalledTimes(1);
    expect(editDay.mock.calls[0][0]).toMatchObject({ project: P, edit: { day: "2026-12-29", change: { case: "order", value: { tasks: ["FT-3", "FT-2", "FT-4"] } } } });
    expect(ids()).toEqual(["FT-3", "FT-2", "FT-4"]);

    refuse(new Error("the Day of 2026-12-29 is past"));
    await settled();
    expect(ids()).toEqual(["FT-2", "FT-3", "FT-4"]);
    expect(document.querySelector('.f-edit [role="alert"]')!.textContent).toContain("is past");
    expect(document.activeElement).toBe(button("Earlier"));
  });

  it("adds a task the field finds, and one only the tracker knows by its id", async () => {
    const pool = [...day().candidates, create(DayCandidateSchema, { task: ref("FT-990", "Rebuild it") })];
    const { root } = await open(day({ candidates: pool }));
    vi.spyOn(api.tasks, "findTasks").mockResolvedValue({ tasks: [] } as never);
    const editDay = vi.spyOn(api.day, "editDay").mockResolvedValue({ day: day() } as never);
    const field = root.querySelector<HTMLInputElement>(".f-day-add input")!;
    for (const text of ["rename", "FT-99"]) {
      await typeIn(field, text);
      await press("Enter");
    }
    expect(editDay.mock.calls.map((c) => c[0].edit!.change)).toEqual([
      { case: "added", value: { task: "FT-6" } },
      { case: "added", value: { task: "FT-99" } },
    ]);
  });

  it("hides every control from a device that may only read", async () => {
    const { root } = await open(editable(), [procs.day]);
    expect(root.querySelectorAll('[id^="day-task-"]').length).toBe(4);
    expect(root.querySelector(".f-btn")).toBeNull();
    expect(root.querySelector(".f-day-add")).toBeNull();
  });

  it("says a past day is one, with the way back and nothing to change", async () => {
    const { root } = await open(day({ date: "2026-12-20", editable: false, earlier: "2026-12-19" }));
    expect(root.querySelector("h1")!.textContent).toContain("20 December");
    expect(root.textContent).toContain("A past day.");
    expect([...root.querySelectorAll("nav a")].map((a) => a.textContent)).toEqual(["Back to today", "Earlier: 19 Dec"]);
    expect(root.querySelector(".f-btn")).toBeNull();
  });

  it("drops a slow read that a change overtook, and reads once more for all that moved meanwhile", async () => {
    const waits = create(ProgressSchema, { step: "built", mover: "blocked" });
    const plain = (note: string) => day({ tasks: [task("FT-2", "a", { progress: waits, note })] });
    const { root, getDay } = await open(plain("old"));
    let answer = (_: unknown) => {};
    getDay.mockImplementationOnce((() => new Promise((r) => (answer = r))) as never);
    dayChanged.value++;
    dayChanged.value++;
    await settled();
    expect(getDay).toHaveBeenCalledTimes(2);

    vi.spyOn(api.day, "editDay").mockResolvedValue({ day: plain("new") } as never);
    key("FT-2", "edit").click();
    await settled();
    await typeIn(root.querySelectorAll<HTMLInputElement>(".f-edit > .cols input")[1], "new");
    await press("Escape");
    expect(root.textContent).toContain("new");
    getDay.mockResolvedValue({ day: plain("new") } as never);
    answer({ day: plain("old") });
    await settled();
    expect(rowOf("FT-2").textContent).toContain("new");
    expect(getDay).toHaveBeenCalledTimes(3);
  });

  it("reads the Day again when a run of one of its tasks moves, and not for another's", async () => {
    const { getDay } = await open(day());
    const run = (task: string, leaf: string) => ({ run: { task, leaf, root: "/code/widgets.FT-2-x", capture: 0, plan: 0, ship: 0, ask: "" } });
    const set = async (...list: ReturnType<typeof run>[]) => {
      runs.value = list as never;
      await settled();
    };
    await set();
    expect(getDay).toHaveBeenCalledTimes(1);
    await set(run("FT-500", "pr"));
    expect(getDay).toHaveBeenCalledTimes(1);
    await set(run("ft-2", "review"));
    expect(getDay).toHaveBeenCalledTimes(2);
    expect(getDay.mock.calls[1][0]).toMatchObject({ check: false });
    await set(run("ft-2", "review"));
    expect(getDay).toHaveBeenCalledTimes(2);
  });
});

describe("a bundle in the Day", () => {
  const member = (id: string, title: string, step: string, who = "", given = false) =>
    create(BundleMemberSchema, {
      task: ref(id, title),
      progress: create(ProgressSchema, { step }),
      signOff: who ? create(SignOffSchema, { who, given }) : undefined,
    });

  const members = () => [
    member("FT-2", "Three quick repairs", "reviewed"),
    member("FT-21", "A fix that came later", "ready", "Ann", true),
    create(BundleMemberSchema, {
      task: ref("FT-22", "Merged into the branch"),
      pr: create(PrRefSchema, { number: 61, title: "Its own request", url: "https://example.com/pull/61" }),
      progress: create(ProgressSchema, { step: "reviewed", mover: "blocked", move: "waiting for Bo to sign off FT-22", holds: ["sign-off"] }),
      signOff: create(SignOffSchema, { who: "Bo" }),
    }),
  ];

  const bundled = () => {
    const d = day();
    d.tasks[1].members = members();
    d.tasks[1].progress = create(ProgressSchema, {
      step: "reviewed",
      mover: "blocked",
      move: "waiting for Bo to sign off FT-22",
      holds: ["sign-off"],
    });
    return d;
  };

  it("counts the tasks and where their sign-offs stand", () => {
    expect(bundleSummary(members())).toBe("3 tasks ship together: 1 accepted, 1 waiting");
    expect(bundleSummary(members().map((m) => ({ ...m, signOff: undefined })))).toBe("3 tasks ship together");
  });

  it("is one circle and one card that opens to its members, each with its own steps and sign-off", () => {
    const d = bundled();
    const plain = day();
    const circles = (x: Day) => mount(<Timeline day={x} />).querySelectorAll("circle").length;
    expect(circles(d)).toBe(circles(plain));

    const root = mount(<DayBody day={d} project={P} now={0} actions={noop} work={{}} />);
    const card = root.querySelector("#day-task-FT-2")!;
    expect(card.querySelector(".f-bundle summary")!.textContent).toBe("3 tasks ship together: 1 accepted, 1 waiting");

    const rows = [...card.querySelectorAll(".f-bundle .f-row")];
    expect(rows.map((r) => r.getAttribute("data-member"))).toEqual(["FT-2", "FT-21", "FT-22"]);
    expect(rows.map((r) => r.querySelector(".f-stepbox .name")?.textContent)).toEqual(["Reviewed", "Ready", "Reviewed"]);
    expect(rows.map((r) => r.querySelector(".f-signoff .f-tag")?.textContent ?? "")).toEqual(["", "Accepted by Ann", "Bo has to accept it"]);
    expect(rows[2].querySelector('a[href="https://example.com/pull/61"]')).not.toBeNull();

    // the card's own move names the task and the person
    expect(card.querySelector(":scope > .f-task > .m")!.textContent).toContain("waiting for Bo to sign off");

    // a task shipped alone opens to nothing
    expect(root.querySelector("#day-task-FT-3 .f-bundle")).toBeNull();
  });

  it("records a sign-off with one call, and draws no tick for a caller who may not", async () => {
    const calls: unknown[][] = [];
    const bundle = (lead: string): BundleActions => ({
      give: async (task, on) => void calls.push(["give", lead, task, on]),
      needs: async (task, who) => void calls.push(["needs", lead, task, who]),
      add: async (task) => void calls.push(["add", lead, task]),
    });

    const readOnly = mount(<DayBody day={bundled()} project={P} now={0} actions={noop} />);
    expect(readOnly.querySelector(".f-bundle button")).toBeNull();
    expect(readOnly.querySelector(".f-bundle form")).toBeNull();

    const root = mount(<DayBody day={bundled()} project={P} now={0} actions={noop} work={{ bundle }} />);
    const rows = [...root.querySelectorAll("#day-task-FT-2 .f-bundle .f-row")];

    (rows[2].querySelector('button[aria-label="Mark accepted: FT-22, by Bo"]') as HTMLButtonElement).click();
    (rows[1].querySelector('button[aria-label="Take back the acceptance of FT-21"]') as HTMLButtonElement).click();
    await tick();
    await tick();
    expect(calls).toEqual([
      ["give", "FT-2", "FT-22", true],
      ["give", "FT-2", "FT-21", false],
    ]);

    // nobody has to accept the first member yet: the form names the person
    (rows[0].querySelector(".f-signoff button") as HTMLButtonElement).click();
    await tick();
    const who = rows[0].querySelector(".f-signoff form") as HTMLFormElement;
    (who.querySelector('input[name="who"]') as HTMLInputElement).value = "Cy";
    who.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    await tick();
    expect(calls[2]).toEqual(["needs", "FT-2", "FT-2", "Cy"]);
  });

  it("draws every member done once the bundle's request merged, with nothing left to tick", () => {
    const d = bundled();
    d.tasks[1].state = DayTaskState.FINISHED;
    d.tasks[1].landedAt = timestampFromDate(seven);
    d.tasks[1].progress = create(ProgressSchema, { step: "done" });
    for (const m of d.tasks[1].members) m.progress = create(ProgressSchema, { step: "done" });

    const bundle = (): BundleActions => ({ give: async () => undefined, needs: async () => undefined });
    const root = mount(<DayBody day={d} project={P} now={0} actions={noop} work={{ bundle }} />);
    const rows = [...root.querySelectorAll("#day-task-FT-2 .f-bundle .f-row")];

    expect(rows.length).toBe(3);
    expect(rows.every((r) => r.querySelector(".f-stepbox .name")?.textContent === "Done")).toBe(true);
    expect(root.querySelector("#day-task-FT-2 .f-bundle button")).toBeNull();
  });

  it("asks the server to sign off and reads the Day again with no host check", async () => {
    caller.value = create(CallerSchema, { local: true });
    vi.spyOn(api.day, "getPick").mockResolvedValue({} as never);
    const getDay = vi.spyOn(api.day, "getDay").mockResolvedValue({ day: bundled() } as never);
    const signOff = vi.spyOn(api.bundle, "signOff").mockResolvedValue({} as never);

    const root = mount(<DayView project={P} date="2026-12-29" />);
    await tick();
    await tick();

    (root.querySelector('button[aria-label="Mark accepted: FT-22, by Bo"]') as HTMLButtonElement).click();
    await tick();
    await tick();

    expect(signOff.mock.calls.map((c) => c[0])).toEqual([{ project: P, task: "FT-22", change: { case: "given", value: true } }]);
    expect(getDay.mock.calls.at(-1)![0]).toEqual({ project: P, date: "2026-12-29", check: false });
  });
});

describe("a Day that changed elsewhere", () => {
  it("is read with a host check on opening, and again with none when a Day row arrives", async () => {
    caller.value = create(CallerSchema, { local: true });
    vi.spyOn(api.day, "getPick").mockResolvedValue({} as never);
    const getDay = vi.spyOn(api.day, "getDay").mockResolvedValue({ day: day() } as never);

    mount(<DayView project={P} date="2026-12-29" />);
    await tick();
    await tick();
    expect(getDay.mock.calls.map((c) => c[0])).toEqual([{ project: P, date: "2026-12-29", check: true }]);

    dayChanged.value++;
    await tick();
    await tick();
    expect(getDay.mock.calls.length).toBe(2);
    expect(getDay.mock.calls[1][0]).toEqual({ project: P, date: "2026-12-29", check: false });
  });
});
