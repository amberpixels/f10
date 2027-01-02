import { create, type MessageInitShape } from "@bufbuild/protobuf";
import "preact/compat";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { PrRefSchema, ProgressSchema } from "../../../gen/f10/v1/board_pb";
import { DaySchema, DayTaskSchema, DayTaskState, type Day } from "../../../gen/f10/v1/day_pb";
import { TaskRefSchema } from "../../../gen/f10/v1/tasks_pb";
import { mount, press, settled, unmountAll } from "../kit/testing";
import { keysNow, onKey } from "../shell/keys";
import { DayBlocks } from "./DayBlocks";
import { MergeRail } from "./MergeRail";
import { nowOf } from "../nowOf";
import { known, knowing } from "../testing";
import { listingOf } from "./read";
import { type Item, itemsOf, type Size } from "./order";
import { listView, setTimeline, timelineOf, timelineView } from "./view";
import { ViewOptions } from "./ViewOptions";

const P = "/code/widgets";

beforeEach(() => knowing(known("widgets"), known("gadgets")));
afterEach(() => {
  unmountAll();
  timelineView.set("line");
  listView.set("move");
  localStorage.clear();
  vi.restoreAllMocks();
});

const p = (o: MessageInitShape<typeof ProgressSchema>) => create(ProgressSchema, o);
const task = (id: string, title: string, o: MessageInitShape<typeof DayTaskSchema> = {}) =>
  create(DayTaskSchema, { task: create(TaskRefSchema, { id, title }), state: DayTaskState.PLANNED, ...o });
const day = (tasks: Day["tasks"], next = ""): Day => create(DaySchema, { date: "2026-12-29", editable: true, tasks, next });

const L = (d: Day) => listingOf(nowOf(d));

const four = day(
  [
    task("FT-1", "Landed", { state: DayTaskState.FINISHED }),
    task("FT-2", "Three quick repairs", { label: "repairs", progress: p({ mover: "person", viewer: true, move: "review it" }) }),
    task("FT-3", "A home page per project", { progress: p({ mover: "agent", move: "at review" }) }),
    task("FT-4", "Tidy the picker", { progress: p({ mover: "person", who: "Mara", move: "approve it" }) }),
    task("FT-5", ""),
    task("FT-6", "Closed unmerged", { state: DayTaskState.CLOSED }),
  ],
  "FT-3",
);
const sized = (d: Day, ...sizes: Size[]): Item[] => itemsOf(d).map((x, i) => ({ ...x, size: sizes[i], known: true }));
const links = (root: Element) => [...root.querySelectorAll<HTMLAnchorElement>("[data-task]")];

describe.each([
  ["MergeRail", MergeRail],
  ["DayBlocks", DayBlocks],
])("%s", (_, View) => {
  it("links each planned task to its page in the Day's order, and says the whole of it", () => {
    const root = mount(<View listing={L(four)} project={P} />);
    expect(links(root).map((a) => a.getAttribute("aria-label"))).toEqual([
      "1. FT-2 Three quick repairs. Size not known. You: review it",
      "2. FT-3 A home page per project. Size not known. Agent: at review. Next in the order",
      "3. FT-4 Tidy the picker. Size not known. Mara: approve it",
      "4. FT-5. Size not known. No move known",
    ]);
    expect(links(root)[0].getAttribute("href")).toBe(`/widgets/tasks/FT-2`);
  });

  it("gives each of the four sides a look, and the next task a ring", () => {
    const root = mount(<View listing={L(four)} project={P} />);
    expect(links(root).map((a) => ["you", "agent", "wait", "none"].find((s) => a.classList.contains(`f-${s}`)))).toEqual(["you", "agent", "wait", "none"]);
    expect([...root.querySelectorAll(".nx")].map((a) => a.getAttribute("data-task"))).toEqual(["FT-3"]);
  });

  it("draws all four sizes", () => {
    const root = mount(<View listing={L(four)} project={P} items={sized(four, "S", "M", "L", "XL")} />);
    expect(links(root).map((a) => ["s", "m", "l", "xl"].find((s) => a.classList.contains(s)))).toEqual(["s", "m", "l", "xl"]);
    expect(links(root)[3].getAttribute("aria-label")).toContain("Very large");
  });

  it("shows the whole title, the size and the move on focus", async () => {
    const root = mount(<View listing={L(four)} project={P} />);
    await settled();
    await press("Tab"); // the focus counts as the keyboard's
    links(root)[0].focus();
    await vi.waitFor(() => expect(document.querySelector(".f-tip")?.textContent).toBe("FT-2Three quick repairsSize not known. You: review it"));
  });

  it("has one mark for the nine merged tasks, which opens their list", () => {
    const nine = Array.from({ length: 9 }, (_, i) => task(`FT-9${i}`, `Done ${i}`, { state: DayTaskState.FINISHED, pr: create(PrRefSchema, { number: i + 1, state: "merged" }) }));
    const root = mount(
      <>
        <View listing={L(day([...nine, task("FT-2", "One")]))} project={P} />
        <details id="now-finished" />
      </>,
    );
    const marks = root.querySelectorAll<HTMLElement>(".f-merged-mark");
    expect(marks.length).toBe(1);
    expect(marks[0].getAttribute("aria-label")).toBe("9 merged");
    marks[0].click();
    expect(root.querySelector("details")!.open).toBe(true);
  });

  it("draws every task of a day of twenty", () => {
    const root = mount(<View listing={L(day(Array.from({ length: 20 }, (_, i) => task(`FT-${100 + i}`, `Open ${i}`))))} project={P} />);
    expect(links(root).length).toBe(20);
  });

  it("draws nothing for a Day with no planned and no merged task", () => {
    expect(mount(<View listing={L(day([]))} project={P} />).innerHTML).toBe("");
    expect(mount(<View listing={L(day([task("FT-6", "Closed", { state: DayTaskState.CLOSED })]))} project={P} />).innerHTML).toBe("");
  });
});

describe("MergeRail's names", () => {
  const names = (d: Day, items?: Item[]) => [...mount(<MergeRail listing={L(d)} project={P} items={items} />).querySelectorAll(".lbs .lb")].map((l) => [...l.children].map((c) => `${c.className} ${c.textContent}`.trim()));

  it("has the title, with the short name for a narrow stop, and a small task's short name alone", () => {
    expect(names(four, sized(four, "M", "S", "M", "M"))).toEqual([
      ["FT-2", "full Three quick repairs", "short repairs"],
      ["FT-3", "short A home page per project"],
      ["FT-4", "full Tidy the picker", "short Tidy the picker"],
      ["FT-5", "full", "short"],
    ]);
  });

  it("has short names alone past nine stops", () => {
    const ten = day(Array.from({ length: 10 }, (_, i) => task(`FT-${i}`, `The title ${i}`, { label: `name ${i}` })));
    expect(names(ten)[0]).toEqual(["FT-0", "short name 0"]);
  });
});

it("names the steps over their blocks", () => {
  const d = day([task("FT-2", "One"), task("FT-3", "Two"), task("FT-4", "Three", { after: [create(TaskRefSchema, { id: "FT-3" })] })]);
  const root = mount(<DayBlocks listing={L(d)} project={P} />);
  expect([...root.querySelectorAll(".f-waves > li")].map((s) => [s.querySelector(".wn")!.textContent, links(s).length])).toEqual([
    ["Can go together", 2],
    ["After 2", 1],
  ]);
});

describe("ViewOptions", () => {
  const radio = (value: string) => document.querySelector<HTMLInputElement>(`.f-view input[value="${value}"]`)!;
  const panel = () => document.querySelector<HTMLElement>(".f-view")!;
  const key = () => keysNow().find((k) => k.key === "V");

  it("opens with V, applies a choice at once and stays open", async () => {
    mount(<ViewOptions timeline list />);
    await settled();
    expect(panel().hidden).toBe(true);
    key()!.run();
    await settled();
    expect(panel().hidden).toBe(false);
    expect(radio("line").checked).toBe(true);
    radio("blocks").click();
    radio("order").click();
    await settled();
    expect([timelineView.now.value, listView.now.value]).toEqual(["blocks", "order"]);
    expect(radio("blocks").checked).toBe(true);
    expect(panel().hidden).toBe(false);
  });

  it("comes into view before V opens it, on a page scrolled past it", async () => {
    const root = mount(<ViewOptions timeline list />);
    await settled();
    const calls: string[] = [];
    root.querySelector<HTMLElement>(".f-viewkey")!.scrollIntoView = () => void calls.push(panel().hidden ? "closed" : "open");
    key()!.run();
    await settled();
    expect(calls).toEqual(["closed"]);
    expect(panel().hidden).toBe(false);
  });

  it("leaves V to a field that has the focus", async () => {
    const root = mount(
      <>
        <ViewOptions timeline list />
        <input />
      </>,
    );
    await settled();
    document.addEventListener("keydown", onKey);
    root.querySelector<HTMLElement>(":scope > input")!.dispatchEvent(new KeyboardEvent("keydown", { key: "v", bubbles: true }));
    await settled();
    expect(panel().hidden).toBe(true);
    root.dispatchEvent(new KeyboardEvent("keydown", { key: "v", bubbles: true }));
    await settled();
    document.removeEventListener("keydown", onKey);
    expect(panel().hidden).toBe(false);
  });

  it.each([
    [true, false, ["Timeline"]],
    [false, true, ["List"]],
  ])("has no choice for a part the page lacks: timeline %s, list %s", async (timeline, list, legends) => {
    const root = mount(<ViewOptions timeline={timeline} list={list} />);
    await settled();
    expect([...root.querySelectorAll("legend")].map((l) => l.textContent)).toEqual(legends);
  });

  it("is no key at all with neither part", async () => {
    const root = mount(<ViewOptions timeline={false} list={false} />);
    await settled();
    expect(root.innerHTML).toBe("");
    expect(key()).toBeUndefined();
  });
});

describe("the choice", () => {
  const again = async () => {
    vi.resetModules();
    return import("./view");
  };
  beforeEach(() => localStorage.clear());

  it("is there after a reload", async () => {
    timelineView.set("blocks");
    listView.set("order");
    const next = await again();
    expect([next.timelineView.now.value, next.listView.now.value]).toEqual(["blocks", "order"]);
  });

  it("is the default for a stored word it does not know", async () => {
    localStorage.setItem("f10.today.timeline", "spiral");
    const { timelineOf } = await again();
    expect([timelineOf(false), timelineOf(true)]).toEqual(["off", "line"]);
  });

  it.each([
    ["", "off", "line"],
    ["line", "line", "line"],
    ["blocks", "blocks", "blocks"],
  ])("has the timeline off unless somebody turned it on or the layout names it: %j", async (kept, plain, named) => {
    if (kept) localStorage.setItem("f10.today.timeline", kept);
    const { timelineOf } = await again();
    expect([timelineOf(false), timelineOf(true)]).toEqual([plain, named]);
  });

  it("turns the timeline off without hiding another project's that names it", () => {
    setTimeline("blocks", false);
    setTimeline("off", false);
    expect([timelineOf(false), timelineOf(true)]).toEqual(["off", "line"]);
    setTimeline("off", true);
    expect(timelineOf(true)).toBe("off");
  });

  it("lasts for the visit where storage is refused", () => {
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new Error("denied");
    });
    timelineView.set("blocks");
    expect(timelineView.now.value).toBe("blocks");
  });
});
