import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import { DayCandidateSchema, DayCarriedSchema, DaySchema, DayTaskSchema, DayTaskState } from "../../../gen/f10/v1/day_pb";
import { DayWindowSchema } from "../../../gen/f10/v1/events_pb";
import { NowCalendarSchema, NowHeldSchema } from "../../../gen/f10/v1/now_pb";
import { TaskRefSchema } from "../../../gen/f10/v1/tasks_pb";
import { mount, settled, unmountAll } from "../kit/testing";
import { listingOf } from "../now/read";
import { nowOf } from "../nowOf";
import { caller } from "../session";
import { api } from "../store";
import { known, knowing } from "../testing";
import { CandidateRow } from "./Candidates";
import { FinishedView } from "./Finished";
import { ListingBody, type NowActions, NowView } from "./Now";

const P = "/code/widgets";

beforeEach(() => knowing(known("widgets"), known("gadgets")));
const ref = (id: string) => create(TaskRefSchema, { id, title: `Title ${id}` });
const at = (d: number, h: number) => timestampFromDate(new Date(Date.UTC(2026, 11, d, h)));
const noon = Date.UTC(2026, 11, 29, 12);
const until = (d: number, h: number) => create(DayWindowSchema, { end: at(d, h), zone: "Europe/Berlin" });
const task = (id: string, o: MessageInitShape<typeof DayTaskSchema> = {}) => create(DayTaskSchema, { task: ref(id), state: DayTaskState.PLANNED, ...o });
const tuesday = create(NowCalendarSchema, { date: "2026-12-29", zone: "Europe/Berlin", working: true, startsAt: at(29, 4), changesAt: at(30, 4) });

const now = (more: MessageInitShape<typeof DaySchema> = {}, calendar = tuesday) =>
  nowOf(
    create(DaySchema, {
      tasks: [
        task("FT-1", { state: DayTaskState.FINISHED, landedAt: at(29, 9) }),
        task("FT-2", { must: true, yours: ["must"], leftOverSince: "2026-12-28", window: until(29, 12) }),
        task("FT-3", { must: true, mustSince: "2026-12-28", windowMissed: true, window: until(28, 17) }),
        task("FT-4", { carried: create(DayCarriedSchema, { from: "2026-12-24", reason: "users are on", stage: "ready", next: "only the merge is left" }) }),
      ],
      ...more,
    }),
    {
      calendar,
      held: [
        create(NowHeldSchema, { task: ref("FT-5"), putOff: true, at: at(29, 8), reason: "late", backOn: "2026-12-30", window: until(30, 6) }),
        create(NowHeldSchema, { task: ref("FT-6"), putOff: true, at: at(29, 9), backOn: "2027-01-04", dayNamed: true }),
        create(NowHeldSchema, { task: ref("FT-7"), putOff: true, at: at(28, 9), backOn: "2027-01-05", dayNamed: true }),
      ],
    },
  );

const actions = (o: Partial<NowActions> = {}): NowActions => {
  const none = async () => {};
  return { order: none, resetOrder: none, group: none, note: none, remove: none, add: none, putOff: async () => ({ backOn: "", dayNamed: false }), must: none, ...o };
};
const row = (id: string) => document.getElementById(`day-task-${id}`)!;
const button = (label: string) => [...document.querySelectorAll<HTMLButtonElement>("button")].find((b) => (b.getAttribute("aria-label") ?? b.textContent)!.trim() === label)!;

afterEach(() => {
  unmountAll();
  vi.restoreAllMocks();
  vi.useRealTimers();
  caller.value = null;
});

describe("Now on a working day", () => {
  it("says what an earlier day left, what is due and what was missed", () => {
    mount(<ListingBody listing={listingOf(now())} project={P} now={noon - 30 * 60_000} />);
    const said = (id: string) => row(id).textContent!;
    expect(said("FT-2")).toContain("Must be done today");
    expect(said("FT-2")).toContain("Left over since 28 Dec");
    expect(said("FT-2")).toContain("Closes in 30 min: must land before 13:00, Berlin time");
    expect(said("FT-3")).toContain("Had to be done on 28 Dec");
    expect(said("FT-3")).toContain("Missed its time: before 18:00 on 28 Dec, Berlin time");
    expect(said("FT-4")).toContain("Put off on 24 Dec: users are on (then ready, only the merge is left)");
    expect(document.querySelector("#now-finished summary")!.textContent).toMatch(/^1 (merged|finished) today$/);
  });

  it("lists what was put off today, and gives the next working day no date", () => {
    mount(<ListingBody listing={listingOf(now())} project={P} now={noon} />);
    const rows = [...document.querySelectorAll('[data-block="moved"] .f-muted')].map((r) => r.textContent);
    expect(rows).toEqual(["To the next working day: late. Must land before 07:00, Berlin time", "To 4 Jan"]);
  });

  it("puts a task off to the next working day with one key", async () => {
    const putOff = vi.fn(async () => ({ backOn: "2026-12-30", dayNamed: false }));
    const l = listingOf(now({ tasks: [task("FT-2", { progress: { step: "ready", mover: "person", viewer: true, move: "merge it" } })] }));
    mount(<ListingBody listing={l} project={P} now={noon} actions={actions({ putOff })} work={{}} />);
    button("Next working day").click();
    await settled();
    expect(putOff.mock.calls).toEqual([["FT-2", { reason: "" }]]);
    expect(document.querySelector(".said")!.textContent).toContain("is put off to the next working day.");
  });

  it("takes a date and times in the edit form, and what must be done today", async () => {
    const putOff = vi.fn(async () => ({ backOn: "2027-01-04", dayNamed: true }));
    const must = vi.fn(async () => {});
    mount(<ListingBody listing={listingOf(now())} project={P} now={noon} actions={actions({ putOff, must })} />);
    row("FT-2").querySelector<HTMLElement>('[data-key="edit"]')!.click();
    await settled();
    const tick = document.querySelector<HTMLInputElement>('.f-edit input[type="checkbox"]')!;
    expect(tick.checked).toBe(true);
    // a proposal's word is ticked too, so it can be cleared
    row("FT-3").querySelector<HTMLElement>('[data-key="edit"]')!.click();
    await settled();
    expect(document.querySelector<HTMLInputElement>('.f-edit input[type="checkbox"]')!.checked).toBe(true);
    row("FT-2").querySelector<HTMLElement>('[data-key="edit"]')!.click();
    await settled();
    document.querySelector<HTMLInputElement>('.f-edit input[type="checkbox"]')!.click();
    await settled();
    expect(must.mock.calls).toEqual([["FT-2", false]]);

    [...document.querySelectorAll<HTMLButtonElement>(".f-edit button")].find((b) => b.textContent === "Put off")!.click();
    await settled();
    const form = document.querySelector<HTMLFormElement>('form[data-form="put-off"]')!;
    for (const [name, value] of [["to", "2027-01-04"], ["before", "07:00"], ["reason", "users are on"]]) form.querySelector<HTMLInputElement>(`[name="${name}"]`)!.value = value;
    form.requestSubmit();
    await settled();
    expect(putOff.mock.calls).toEqual([["FT-2", { reason: "users are on", to: "2027-01-04", from: "", before: "07:00" }]]);
    expect(document.querySelector(".said")!.textContent).toContain("is put off to 4 Jan.");
  });

  it("has the date beside its title, a day off included, and is read again once the reading changes", async () => {
    caller.value = create(CallerSchema, { local: true });
    vi.useFakeTimers({ now: noon, toFake: ["Date", "setInterval", "clearInterval"] });
    const off = create(NowCalendarSchema, { ...tuesday, date: "2027-01-02", working: false, changesAt: at(29, 13) });
    const getNow = vi.spyOn(api.now, "getNow").mockResolvedValue({ now: now({}, off) } as never);
    mount(<NowView project={P} />);
    await settled();
    expect(document.querySelector("[data-date]")!.textContent).toBe("Saturday, 2 January. Not a working day");
    const before = getNow.mock.calls.length;
    vi.advanceTimersByTime(50 * 60_000);
    await settled();
    expect(getNow).toHaveBeenCalledTimes(before);
    vi.advanceTimersByTime(11 * 60_000);
    await settled();
    expect(getNow.mock.calls.length).toBeGreaterThan(before);
  });
});

it("a candidate says when it is back", () => {
  const c = (o: MessageInitShape<typeof DayCandidateSchema>) => create(DayCandidateSchema, { task: ref("FT-5"), putOff: true, putOffAt: timestampFromDate(new Date()), ...o });
  expect(mount(<CandidateRow c={c({ backOn: "2026-12-30" })} project={P} />).textContent).toContain("Put off just now, back on the next working day");
  expect(mount(<CandidateRow c={c({ backOn: "2027-01-04", dayNamed: true })} project={P} />).textContent).toContain("back on 4 Jan");
  expect(mount(<CandidateRow c={c({})} project={P} />).textContent).not.toContain("back on");
});

it("what was finished past midnight is under the day it was worked on", async () => {
  caller.value = create(CallerSchema, { local: true });
  vi.spyOn(api.now, "getFinished").mockResolvedValue({ tasks: [{ task: ref("FT-1"), landedAt: at(29, 0), date: "2026-12-28" }], today: "2026-12-28" } as never);
  const root = mount(<FinishedView project={P} date="" until="2026-12-29" />);
  await settled();
  expect([...root.querySelectorAll("[data-date]")].map((s) => s.getAttribute("data-date"))).toEqual(["2026-12-28"]);
});
