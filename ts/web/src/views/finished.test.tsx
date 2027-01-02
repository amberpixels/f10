import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { PrRefSchema } from "../../../gen/f10/v1/board_pb";
import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import { DaySchema, DayTaskSchema, DayTaskState, type Day } from "../../../gen/f10/v1/day_pb";
import { type FinishedTask, FinishedTaskSchema } from "../../../gen/f10/v1/now_pb";
import { TaskRefSchema } from "../../../gen/f10/v1/tasks_pb";
import { P as procs } from "../api";
import { dashboard } from "../custom/look";
import { DashboardPageSchema, DashboardSchema } from "../../../gen/f10/v1/projects_pb";
import { addDays } from "../day";
import { mount, settled, unmountAll } from "../kit/testing";
import { caller } from "../session";
import { api, dayChanged } from "../store";
import { known, knowing } from "../testing";
import { byDate, FinishedView } from "./Finished";

const P = "/code/widgets";

beforeEach(() => knowing(known("widgets"), known("gadgets")));
const ref = (id: string) => create(TaskRefSchema, { id, title: `Title ${id}` });
const landing = (id: string, at: Date, number = 0): FinishedTask =>
  create(FinishedTaskSchema, { task: ref(id), landedAt: timestampFromDate(at), pr: number ? create(PrRefSchema, { number, url: `https://example.com/pull/${number}` }) : undefined });

afterEach(() => {
  unmountAll();
  vi.restoreAllMocks();
  caller.value = null;
  dashboard.value = null;
});

function serve(tasks: FinishedTask[], day?: Day) {
  caller.value = create(CallerSchema, { local: true });
  return {
    finished: vi.spyOn(api.now, "getFinished").mockResolvedValue({ tasks } as never),
    day: vi.spyOn(api.day, "getDay").mockResolvedValue({ day: day ?? create(DaySchema, { date: "2026-12-20" }) } as never),
  };
}
const links = (root: Element) => [...root.querySelectorAll(".f-finished-nav a")].map((a) => [a.textContent, a.getAttribute("href")!.replace(/^\/widgets\/(home|tasks)/, "")]);

describe("what was finished", () => {
  it("is grouped by the date it landed on in the zone, across midnight, the newest first", () => {
    const tasks = [landing("FT-1", new Date("2026-12-28T21:30:00Z")), landing("FT-2", new Date("2026-12-28T22:30:00Z")), landing("FT-3", new Date("2026-12-29T09:00:00Z"))];
    const ids = (zone: string) => byDate(tasks, zone).map((g) => [g.date, ...g.tasks.map((t) => t.task!.id)]);
    expect(ids("Europe/Athens")).toEqual([
      ["2026-12-29", "FT-3", "FT-2"],
      ["2026-12-28", "FT-1"],
    ]);
    expect(ids("UTC")).toEqual([
      ["2026-12-29", "FT-3"],
      ["2026-12-28", "FT-2", "FT-1"],
    ]);
  });

  it("lists two weeks, with both landings of one task and a task with no request", async () => {
    const { finished, day } = serve([landing("FT-1", new Date(2026, 11, 10, 9), 7), landing("FT-1", new Date(2026, 11, 12, 9), 8), landing("FT-2", new Date(2026, 11, 12, 10))]);
    const root = mount(<FinishedView project={P} date="" until="2026-12-14" />);
    await settled();
    expect(finished.mock.calls[0][0]).toMatchObject({ project: P, from: "2026-12-01", to: "2026-12-14" });
    expect(day).toHaveBeenCalledTimes(1);
    expect(root.querySelector("[data-saved-day]")).toBeNull();
    expect([...root.querySelectorAll("[data-date]")].map((s) => [s.getAttribute("data-date"), ...[...s.querySelectorAll("[data-task]")].map((r) => r.getAttribute("data-task"))])).toEqual([
      ["2026-12-12", "FT-2", "FT-1"],
      ["2026-12-10", "FT-1"],
    ]);
    expect(root.textContent).toContain("Finished at 10:00");
    expect(root.textContent).toContain("Merged at 09:00");
    expect(links(root)[1]).toEqual(["Earlier", "/finished?until=2026-11-30"]);
  });

  it("keeps both rows of a task finished twice on one date with no request, when the list is drawn again", async () => {
    const twice = [landing("FT-2", new Date(2026, 11, 12, 9)), landing("FT-2", new Date(2026, 11, 12, 15))];
    const { finished } = serve(twice);
    const root = mount(<FinishedView project={P} date="" until="2026-12-14" />);
    await settled();
    finished.mockResolvedValue({ tasks: [...twice, landing("FT-3", new Date(2026, 11, 12, 16))] } as never);
    dayChanged.value++;
    await settled();
    expect([...root.querySelectorAll("[data-task]")].map((r) => r.textContent!.match(/at (\d+:\d+)/)![1])).toEqual(["16:00", "15:00", "09:00"]);
  });

  it("shows one date with the Day saved for it, which takes no change", async () => {
    const saved = create(DaySchema, {
      date: "2026-12-20",
      zone: "Europe/Berlin",
      saved: true,
      earlier: "2026-12-19",
      tasks: [create(DayTaskSchema, { task: ref("FT-3"), state: DayTaskState.PLANNED, must: true })],
    });
    const { day } = serve([landing("FT-1", new Date(2026, 11, 20, 9), 7)], saved);
    const root = mount(<FinishedView project={P} date="2026-12-20" until="" />);
    await settled();
    // as it was saved, so the last Day opens on its own date too
    expect(day.mock.calls.map((c) => c[0])).toEqual([{ project: P, date: "2026-12-20", asSaved: true }]);
    expect(root.querySelector("h1")!.textContent).toContain("20 December");
    expect(root.querySelector("[data-saved-day]")!.textContent).toContain("Must be done this day");
    expect([...root.querySelectorAll(".f-btn")].map((b) => b.textContent)).toEqual(["View"]);
    expect(links(root)).toEqual([
      ["Back to Home", ""],
      ["All dates", "/finished?until=2026-12-20"],
      ["Earlier plan: 19 Dec", "/finished/2026-12-19"],
    ]);
  });

  it("shows a saved Day on which nothing landed, and says so for a date with neither", async () => {
    const { day } = serve([], create(DaySchema, { date: "2026-12-20", saved: true, tasks: [create(DayTaskSchema, { task: ref("FT-3") })] }));
    const one = mount(<FinishedView project={P} date="2026-12-20" until="" />);
    await settled();
    expect(one.querySelector(".f-empty")!.textContent).toContain("Nothing was finished on this day");
    expect(one.querySelector("[data-saved-day]")).not.toBeNull();
    day.mockResolvedValue({ day: create(DaySchema, { date: "2026-12-21" }) } as never);
    const none = mount(<FinishedView project={P} date="2026-12-21" until="" />);
    await settled();
    expect(none.querySelector("[data-saved-day]")).toBeNull();
  });

  it("leads from the list to the newest saved Day, though nothing landed on it", async () => {
    const { day } = serve([], create(DaySchema, { date: "2026-12-30", earlier: "2026-12-20" }));
    const root = mount(<FinishedView project={P} date="" until="" />);
    await settled();
    expect(links(root)).toContainEqual(["Last saved plan: 20 Dec", "/finished/2026-12-20"]);
    unmountAll();
    // the Day of the date it is
    day.mockResolvedValue({ day: create(DaySchema, { date: "2026-12-30", saved: true, earlier: "2026-12-20" }) } as never);
    const same = mount(<FinishedView project={P} date="" until="" />);
    await settled();
    expect(links(same)).toContainEqual(["Last saved plan: 30 Dec", "/finished/2026-12-30"]);
  });

  it("offers the built-in page beside a project's own, and the way back, with View where the built-in one stands in", async () => {
    const saved = create(DaySchema, { date: "2026-12-20", saved: true, tasks: [create(DayTaskSchema, { task: ref("FT-3") })] });
    serve([], saved);
    dashboard.value = { project: P, value: create(DashboardSchema, { pages: [create(DashboardPageSchema, { name: "now", template: "now.html" })] }) };
    vi.spyOn(api.projects, "getDashboardFile").mockResolvedValue({ contentType: "text/html", content: new TextEncoder().encode('<meta name="f10-data" content="2"><p>x</p>') } as never);
    const root = mount(<FinishedView project={P} date="2026-12-20" until="" />);
    await settled();
    expect(links(root).at(-1)).toEqual(["Built-in page", "/finished/2026-12-20?builtin=1"]);
    expect(root.querySelector("iframe")).toBeNull();
    expect(root.querySelectorAll(".f-viewkey").length).toBe(1);
    const own = mount(<FinishedView project={P} date="2026-12-20" until="" builtin />);
    await settled();
    expect(links(own).at(-1)).toEqual(["Project's page", "/finished/2026-12-20"]);
    expect(own.querySelectorAll(".f-viewkey").length).toBe(1);
  });

  it("is read once on opening and again when a row arrives", async () => {
    const { finished } = serve([]);
    // the pages of the tests before let go of the signal a moment after they are gone
    await settled();
    dayChanged.value++;
    mount(<FinishedView project={P} date="" until="" />);
    await settled();
    expect(finished).toHaveBeenCalledTimes(1);
    dayChanged.value++;
    await settled();
    expect(finished).toHaveBeenCalledTimes(2);
  });

  it("asks nothing a token may not read", async () => {
    const { finished, day } = serve([]);
    caller.value = create(CallerSchema, { procedures: [procs.now] });
    const root = mount(<FinishedView project={P} date="2026-12-20" until="" />);
    await settled();
    expect(finished).not.toHaveBeenCalled();
    expect(day).not.toHaveBeenCalled();
    expect(root.textContent).toContain("may not read");
  });

  it("counts dates over a month and a year", () => {
    expect(addDays("2026-12-31", 1)).toBe("2027-01-01");
    expect(addDays("2026-03-01", -14)).toBe("2026-02-15");
  });
});
