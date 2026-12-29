import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { render } from "preact";
// what the kit's Zag controls load: it turns onChange on a text input into input
import "preact/compat";
import { afterEach, describe, expect, it, vi } from "vitest";

import { BundleMemberSchema, PrRefSchema, ProgressSchema, SignOffSchema } from "../../../gen/f10/v1/board_pb";
import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import { DayCandidateSchema, DayCarriedSchema, DayMovedSchema, DayOutSchema, DaySchema, DayTaskSchema, DayTaskState, type Day } from "../../../gen/f10/v1/day_pb";
import { DayGroupSchema, DayWindowSchema } from "../../../gen/f10/v1/events_pb";
import { TaskRefSchema } from "../../../gen/f10/v1/tasks_pb";
import { P as procs } from "../api";
import { groupRuns, moved, R_MAX, R_MIN, radius, sizeText, WARN_MS, windowText, windowWarning } from "../day";
import { caller } from "../session";
import { api, dayChanged } from "../store";
import { bundleSummary, type BundleActions } from "../task/Bundle";
import { DayBody, DayView, Timeline, TIMELINE_MAX, type DayActions } from "./Day";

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
  order: () => {},
  group: () => {},
  note: () => {},
  remove: () => {},
  add: () => {},
  move: () => {},
  must: () => {},
  resetOrder: () => {},
};

afterEach(() => {
  // unmounted, so a page of one test does not read the Day in the next
  for (const r of roots.splice(0)) render(null, r);
  vi.restoreAllMocks();
  document.body.innerHTML = "";
  caller.value = null;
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
    expect(windowText(before7)).toBe("before 07:00 Europe/Berlin");
    expect(windowText(create(DayWindowSchema, { start: timestampFromDate(new Date(seven.getTime() - 3600_000)), end: before7.end, zone: "Europe/Berlin" }))).toBe(
      "06:00-07:00 Europe/Berlin",
    );
    expect(windowText(undefined)).toBe("");

    expect(windowWarning(before7, seven.getTime() - WARN_MS - 60_000)).toBe("");
    expect(windowWarning(before7, seven.getTime() - 25 * 60_000)).toBe("closes in 25 min");
    expect(windowWarning(before7, seven.getTime() + 90 * 60_000)).toBe("closed 1 h 30 min ago");
    expect(windowWarning(create(DayWindowSchema, { start: before7.end }), seven.getTime())).toBe("");
    expect(sizeText(0, 0)).toBe("");
    expect(sizeText(40, 2)).toBe("+40 −2");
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
    expect(cols[1].getAttribute("title")).toBe("Three quick repairs · +1 −0 lines · planned");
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

describe("the Day's cards", () => {
  it("follow the timeline's order, each with its state, the finished ones folded away with their count", () => {
    const root = mount(<DayBody day={day()} project={P} now={seven.getTime() - 25 * 60_000} />);
    const fold = root.querySelector("details.day-finished") as HTMLDetailsElement;
    // the open ones stay in front, numbered from one, and the finished one is behind its count
    const cards = [...fold.querySelectorAll(".day-card"), ...root.querySelectorAll("#day-cards > .day-card")];

    expect(fold.open).toBe(false);
    expect(fold.querySelector("summary")!.textContent).toBe("1 finished");
    expect([...root.querySelectorAll("#day-cards > .day-card .run-head > .day-ordinal")].map((o) => o.textContent)).toEqual(["1", "2", "3"]);
    expect(cards.map((c) => c.querySelector(".ref-name")!.textContent)).toEqual([
      "Load the board at once",
      "Three quick repairs",
      "A home page per project",
      "Tidy the picker",
    ]);
    expect(cards[0].textContent).toContain("finished");
    expect(cards[1].querySelector(".day-next-tag")).not.toBeNull();
    expect(cards[3].textContent).toContain("closed unmerged");

    // a carried task says where it came from, why, and how ready it was
    expect(cards[1].querySelector(".day-carried")!.textContent).toBe("Moved from 2026-12-28: users are on · then ready, only the merge is left");
    expect(cards[1].textContent).toContain("Window: before 07:00 Europe/Berlin");
    expect(cards[1].querySelector(".day-warn")!.textContent).toContain("closes in 25 min");
    expect(cards[1].textContent).toContain("touches billing");
    expect(cards[2].textContent).toContain("+300 −100 lines");
  });

  it("says a window has closed, and stops warning once the task landed", () => {
    const late = seven.getTime() + 10 * 60_000;
    const root = mount(<DayBody day={day()} project={P} now={late} />);
    expect(root.querySelector(".day-warn")!.textContent).toContain("closed 10 min ago");

    const landed = day();
    landed.tasks[1].state = DayTaskState.FINISHED;
    expect(mount(<DayBody day={landed} project={P} now={late} />).querySelector(".day-warn")).toBeNull();
  });

  it("lists what was put off and the candidates to add, by name", () => {
    const root = mount(<DayBody day={day()} project={P} now={0} />);
    const groups = [...root.querySelectorAll(".group")];

    expect(groups[0].querySelector("h3")!.textContent).toBe("Moved");
    expect(groups[0].querySelector("li")!.textContent).toContain("Split the store");
    expect(groups[0].querySelector("li")!.textContent).toContain("to 2026-12-30: deploy alone · before 07:00 Europe/Berlin");
    expect(groups[0].querySelector("li a[href*='/day?']")!.getAttribute("href")).toContain("d=2026-12-30");

    expect(groups[1].querySelector("h3")!.textContent).toBe("Candidates");
    const out = [...groups[1].querySelectorAll("li")];
    expect(out[0].textContent).toContain("Rename the flag");
    expect(out[0].textContent).toContain("fix the red checks");
    expect(out[1].textContent).toContain("removed by you: not this week");
    expect(groups[1].textContent).toContain("and 5 more among the candidates");
    expect(groups[1].querySelector('a[href^="/candidates"]')).not.toBeNull();
    // nothing lists the tasks a proposal left out
    expect(root.textContent).not.toContain("Left out");
  });

  it("marks a must, a change that deploys alone and a task taken over, and folds a note that is no longer true", () => {
    const d = day();
    Object.assign(d.tasks[1], { must: true, alone: true, takenOver: true, noteOutdated: true });
    const card = mount(<DayBody day={d} project={P} now={0} />).querySelectorAll("#day-cards > .day-card")[0];

    expect([...card.querySelectorAll(".run-head .tag")].map((t) => t.textContent)).toEqual(
      expect.arrayContaining(["must today", "deploys alone", "taken over"]),
    );
    const old = card.querySelector("details.day-outdated") as HTMLDetailsElement;
    expect(old.open).toBe(false);
    expect(old.querySelector("s")!.textContent).toBe("touches billing");
    expect([...card.querySelectorAll(":scope > p")].map((p) => p.textContent)).not.toContain("touches billing");
  });

  it("offers to have the agent settle what holds a task, where the caller may", async () => {
    const d = day();
    d.tasks[1].settle = "/f10:catchup";
    const sent: string[][] = [];
    const settle = async (task: string, command: string) => {
      sent.push([task, command]);
      return "Sent to the agent.";
    };

    expect(mount(<DayBody day={d} project={P} now={0} actions={noop} />).querySelector(".day-settle")).toBeNull();

    const root = mount(<DayBody day={d} project={P} now={0} actions={{ ...noop, settle }} />);
    expect(root.querySelectorAll(".day-settle").length).toBe(1);
    (root.querySelector(".day-settle button") as HTMLButtonElement).click();
    await tick();
    await tick();
    expect(sent).toEqual([["FT-2", "/f10:catchup"]]);
    expect(root.querySelector(".day-settle")!.textContent).toContain("Sent to the agent.");
  });

  it("shows no task id or request number outside a reference", () => {
    const root = mount(<DayBody day={day()} project={P} now={0} actions={noop} />);
    const copy = root.cloneNode(true) as Element;
    copy.querySelectorAll("[data-ref]").forEach((e) => e.remove());
    expect(copy.textContent).not.toMatch(/\b[A-Z]+-\d+\b/);
    expect(copy.textContent).not.toMatch(/#\d+/);
    for (const r of root.querySelectorAll("[data-ref]")) expect(r.querySelector(".ref-id"), r.textContent ?? "").not.toBeNull();
  });

  it("is read-only with no actions, and says what to run for a date with no Day", () => {
    const root = mount(<DayBody day={day({ editable: false })} project={P} now={0} />);
    expect(root.querySelector(".day-controls")).toBeNull();
    expect(root.querySelector(".day-add")).toBeNull();
    expect(root.querySelector("button")).toBeNull();

    const fresh = mount(<DayBody day={day({ saved: false, tasks: [day().tasks[1]], moved: [], leftOut: [] })} project={P} now={0} />);
    expect(fresh.textContent).toContain("No Day is saved for this date. Run /f10:dashboard");
    expect(fresh.textContent).toContain("These tasks were put off to it.");
    expect(fresh.querySelectorAll(".day-card").length).toBe(1);
  });
});

describe("changing the Day", () => {
  const change = (el: Element, value: string) => {
    (el as HTMLInputElement).value = value;
    el.dispatchEvent(new Event("change", { bubbles: true }));
  };

  it("calls one action per change", () => {
    const calls: unknown[][] = [];
    const rec =
      (name: string) =>
      (...args: unknown[]) =>
        void calls.push([name, ...args]);
    const actions: DayActions = {
      order: rec("order"),
      group: rec("group"),
      note: rec("note"),
      remove: rec("remove"),
      add: rec("add"),
      move: rec("move"),
      must: rec("must"),
      resetOrder: rec("resetOrder"),
    };

    const root = mount(<DayBody day={day({ handOrder: true })} project={P} now={0} actions={actions} />);
    const cards = [...root.querySelectorAll("details.day-finished .day-card"), ...root.querySelectorAll("#day-cards > .day-card")];

    // the editing is folded away until it is asked for
    expect((cards[1].querySelector("details.day-edit") as HTMLDetailsElement).open).toBe(false);
    expect(cards[1].querySelector("details.day-edit > summary")!.textContent).toBe("Edit");
    expect(cards[1].querySelector("details.day-edit .day-controls")).not.toBeNull();

    // a finished or closed task takes no change
    expect(cards[0].querySelector(".day-controls")).toBeNull();
    expect(cards[3].querySelector(".day-controls")).toBeNull();

    const two = cards[1];
    (two.querySelector('button[aria-label="Move Three quick repairs down"]') as HTMLButtonElement).click();
    // the first open task has nowhere to go up
    expect((two.querySelector('button[aria-label="Move Three quick repairs up"]') as HTMLButtonElement).disabled).toBe(true);
    change(two.querySelector('input[list="day-groups"]')!, "deploy alone");
    change(two.querySelector('.day-controls input[placeholder]')!, "after the backfill");
    const must = two.querySelector('.day-controls input[type="checkbox"]') as HTMLInputElement;
    must.checked = true;
    must.dispatchEvent(new Event("change", { bubbles: true }));
    ([...root.querySelectorAll("button")].find((b) => b.textContent === "Order by what is closest to done") as HTMLButtonElement).click();

    const forms = two.querySelectorAll("form");
    (forms[0].querySelector('input[name="reason"]') as HTMLInputElement).value = "users are on";
    (forms[0].querySelector('input[name="before"]') as HTMLInputElement).value = "07:00";
    forms[0].dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    // the same form with a date moves it to that day, and no earlier day can be picked
    const to = forms[0].querySelector('input[name="to"]') as HTMLInputElement;
    expect(to.min).toBe("2026-12-30");
    to.value = "2027-01-04";
    forms[0].dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    expect(two.textContent).toContain("Back to candidates");
    (forms[1].querySelector('input[name="reason"]') as HTMLInputElement).value = "not today";
    forms[1].dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));

    const add = root.querySelector(".day-add") as HTMLFormElement;
    (add.querySelector("input") as HTMLInputElement).value = " FT-6 ";
    add.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    ([...root.querySelectorAll("button")].find((b) => b.textContent === "Add to today") as HTMLButtonElement).click();

    // the order names the open tasks alone: a finished one has no place to move to
    expect(calls).toEqual([
      ["order", ["FT-3", "FT-2", "FT-4"]],
      ["group", "FT-2", "deploy alone"],
      ["note", "FT-2", "after the backfill"],
      ["must", "FT-2", true],
      ["resetOrder"],
      ["move", "FT-2", "users are on", "", "07:00", ""],
      ["move", "FT-2", "users are on", "", "07:00", "2027-01-04"],
      ["remove", "FT-2", "not today"],
      ["add", "FT-6"],
      ["add", "FT-6"],
    ]);
  });

  it("saves the group and the note on leaving the field, not on each keystroke", () => {
    const group = vi.fn();
    const note = vi.fn();
    const root = mount(<DayBody day={day()} project={P} now={0} actions={{ group, note } as unknown as DayActions} />);
    for (const [at, saved] of [
      ['input[list="day-groups"]', group],
      [".day-controls input[placeholder]", note],
    ] as const) {
      const el = root.querySelector(at) as HTMLInputElement;
      for (const text of ["l", "la", "late"]) {
        el.value = text;
        el.dispatchEvent(new Event("input", { bubbles: true }));
      }
      expect(saved).not.toHaveBeenCalled();
      change(el, "late");
      expect(saved.mock.calls).toEqual([["FT-2", "late"]]);
    }
  });

  it("draws a reorder at once and puts it back when it is refused", async () => {
    caller.value = create(CallerSchema, { local: true });
    vi.spyOn(api.day, "getPick").mockResolvedValue({} as never);
    vi.spyOn(api.day, "getDay").mockResolvedValue({ day: day() } as never);
    const editDay = vi.spyOn(api.day, "editDay").mockRejectedValue(new Error("the Day of 2026-12-29 is past"));

    const root = mount(<DayView project={P} date="" />);
    await tick();
    await tick();

    const names = () => [...root.querySelectorAll(".day-card .run-head .ref-name")].map((n) => n.textContent);
    (root.querySelector('button[aria-label="Move A home page per project up"]') as HTMLButtonElement).click();
    await tick();
    await tick();

    expect(editDay.mock.calls[0][0]).toMatchObject({ project: P, edit: { day: "2026-12-29", change: { case: "order" } } });
    expect(names().slice(0, 3)).toEqual(["Three quick repairs", "A home page per project", "Tidy the picker"]);
    expect(root.querySelector(".error")!.textContent).toContain("is past");
  });

  it("hides every control from a device that may only read", async () => {
    caller.value = create(CallerSchema, { procedures: [procs.day] });
    vi.spyOn(api.day, "getPick").mockResolvedValue({} as never);
    vi.spyOn(api.day, "getDay").mockResolvedValue({ day: day() } as never);

    const root = mount(<DayView project={P} date="" />);
    await tick();
    await tick();

    expect(root.querySelectorAll(".day-card").length).toBe(4);
    expect(root.querySelector(".day-controls")).toBeNull();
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

    const root = mount(<DayBody day={d} project={P} now={0} actions={noop} />);
    const card = root.querySelector("#day-task-FT-2")!;
    expect(card.querySelector(".f-bundle summary")!.textContent).toBe("3 tasks ship together: 1 accepted, 1 waiting");

    const rows = [...card.querySelectorAll(".f-bundle .f-row")];
    expect(rows.map((r) => r.getAttribute("data-member"))).toEqual(["FT-2", "FT-21", "FT-22"]);
    expect(rows.map((r) => r.querySelector(".f-stepbox .name")?.textContent)).toEqual(["Reviewed", "Ready", "Reviewed"]);
    expect(rows.map((r) => r.querySelector(".f-signoff .f-tag")?.textContent ?? "")).toEqual(["", "Accepted by Ann", "Bo has to accept it"]);
    expect(rows[2].querySelector('a[href="https://example.com/pull/61"]')).not.toBeNull();

    // the card's own move names the task and the person
    expect(card.querySelector(":scope > .f-progress")!.textContent).toContain("waiting for Bo to sign off");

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

    const root = mount(<DayBody day={bundled()} project={P} now={0} actions={{ ...noop, bundle }} />);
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
    const root = mount(<DayBody day={d} project={P} now={0} actions={{ ...noop, bundle }} />);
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
