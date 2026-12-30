import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { timestampFromDate, timestampNow } from "@bufbuild/protobuf/wkt";
import { render } from "preact";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { PrRefSchema, ProgressSchema } from "../../../gen/f10/v1/board_pb";
import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import { CandidateWhySchema, DayCandidateSchema, GetCandidatesResponseSchema } from "../../../gen/f10/v1/day_pb";
import { EventSchema } from "../../../gen/f10/v1/events_pb";
import { TaskRefSchema } from "../../../gen/f10/v1/tasks_pb";
import { caller } from "../session";
import { api, dayChanged, onEvent } from "../store";
import { P as procs } from "../api";
import { q, settled } from "../kit/testing";
import { known, knowing } from "../testing";
import { CandidateGroups, CandidatesView, type CandidateActions } from "./Candidates";
import { filtered, groupsOf, outside, POOL_STALE_MS, relationOf, stale } from "./pool";

const P = "/code/widgets";

beforeEach(() => knowing(known("widgets"), known("gadgets")));

const roots: Element[] = [];

function mount(node: preact.ComponentChild) {
  const root = document.createElement("div");
  document.body.append(root);
  render(node, root);
  roots.push(root);
  return root;
}

/** How long a wait for the page's own pauses may take on a busy machine. */
const LONG = { timeout: 4000 };
const ref = (id: string, title = "") => create(TaskRefSchema, { id, title });

const candidate = (id: string, title: string, rule: string, text: string, o: MessageInitShape<typeof DayCandidateSchema> = {}) =>
  create(DayCandidateSchema, { task: ref(id, title), why: create(CandidateWhySchema, { rule, text }), ...o });

const pool = (o: MessageInitShape<typeof GetCandidatesResponseSchema> = {}) =>
  create(GetCandidatesResponseSchema, {
    date: "2026-12-29",
    candidates: [
      candidate("FT-2", "Three quick repairs", "open request", "open PR", {
        pr: create(PrRefSchema, { number: 32, title: "Three quick repairs", checks: "green" }),
        progress: create(ProgressSchema, { step: "reviewed" }),
      }),
      candidate("FT-40", "Rename the flag", "backlog", "backlog", { priority: "high", status: "Todo" }),
      candidate("FT-41", "Tidy the repairs", "related", "follow-up of Three quick repairs", {
        status: "Backlog",
        why: create(CandidateWhySchema, { rule: "related", text: "follow-up of Three quick repairs", related: ref("FT-2", "Three quick repairs") }),
      }),
      candidate("FT-7", "Old idea", "removed", "sent back", { removed: true, reason: "not this week" }),
    ],
    more: 12,
    readAt: timestampNow(),
    hidden: [candidate("FT-50", "Someday", "backlog", "backlog", { hidden: true })],
    notes: ["no open task is in the status Selected"],
    ...o,
  });

const labelled = (root: Element, label: string) => root.querySelector(`button[aria-label="${label}"]`) as HTMLButtonElement;
const tasks = (root: Element) => [...root.querySelectorAll<HTMLElement>('[data-block="candidates"] li')].map((r) => r.dataset.task);
const rowOf = (root: Element, id: string) => root.querySelector(`[data-task="${id}"]`) as HTMLElement;
const box = (root: Element, id: string) => rowOf(root, id).querySelector("input") as HTMLInputElement;

/** choose picks an item of a row's menu. */
async function choose(root: Element, id: string, item: string) {
  labelled(root, `More for ${id}`).click();
  await settled();
  const found = [...rowOf(root, id).querySelectorAll<HTMLElement>('[role="menuitem"]')].find((i) => i.textContent === item)!;
  found.dispatchEvent(new PointerEvent("pointermove", { bubbles: true, pointerType: "mouse" }));
  found.click();
  await settled();
}

const button = (root: Element, text: string, at = 0) =>
  [...root.querySelectorAll("button")].filter((b) => b.textContent === text)[at] as HTMLButtonElement;

afterEach(() => {
  for (const r of roots.splice(0)) render(null, r);
  document.body.innerHTML = "";
  vi.restoreAllMocks();
  caller.value = null;
});

describe("the candidates", () => {
  it("lists each task once in its group, with a reason only where it adds something", () => {
    const root = mount(<CandidateGroups rows={pool().candidates} project={P} />);
    expect([...root.querySelectorAll("section")].map((s) => [s.getAttribute("aria-label"), s.querySelector(".n")!.textContent])).toEqual([
      ["Already started", "1"],
      ["Not started", "3"],
    ]);
    expect(tasks(root)).toEqual(["FT-2", "FT-40", "FT-41", "FT-7"]);

    const second = (id: string) => rowOf(root, id).querySelector(".m")!.textContent;
    expect(second("FT-2")).toBe("Reviewed");
    expect(second("FT-40")).toBe("");
    expect(second("FT-41")).toBe("Follow-up of FT-2 Three quick repairs");
    expect(rowOf(root, "FT-41").querySelector("[data-why] a")!.getAttribute("href")).toContain("FT-2");
    expect(second("FT-7")).toBe("Sent back: not this week");
    expect(rowOf(root, "FT-40").querySelector(".priority")!.textContent).toBe("High");
    // a read-only device gets no control and nothing in its place
    expect(root.querySelector("button, input, .act, .pick")).toBeNull();
  });

  it("lists what was put off first, with its reason, and in no other group", () => {
    const off = create(DayCandidateSchema, {
      task: ref("FT-60", "Split the store"), putOff: true, putOffAt: timestampFromDate(new Date(Date.now() - 2 * 3600_000)), reason: "users are on",
      why: { rule: "put off", text: "put off" }, pr: { number: 60, state: "open" }, progress: { step: "ready" },
    });
    const rows = [...pool().candidates, off];
    expect(groupsOf(rows).map((g) => g.name)).toEqual(["Put off", "Already started", "Not started"]);
    expect(groupsOf(rows)[1].rows.map((c) => c.task!.id)).not.toContain("FT-60");
    expect(filtered("pr", rows).map((c) => c.task!.id)).toContain("FT-60");
    const root = mount(<CandidateGroups rows={rows} project={P} />);
    expect([...rowOf(root, "FT-60").querySelectorAll("[data-why]")].map((e) => e.textContent)).toEqual(["Put off 2 h ago: users are on"]);
  });

  it("offers only what the token may do", () => {
    const only = (actions: CandidateActions) => {
      const root = mount(<CandidateGroups rows={pool().candidates} project={P} actions={actions} />);
      return [!!labelled(root, "Add FT-2 to Now"), [...rowOf(root, "FT-2").querySelectorAll('[role="menuitem"]')].map((i) => i.textContent)];
    };
    expect(only({ add: () => {} })).toEqual([true, []]);
    expect(only({ hide: () => {} })).toEqual([false, ["Not a candidate"]]);
  });

  it("tells a found task the pool lists from one it does not", () => {
    expect(outside([ref("FT-2"), ref("ft-50"), ref("FT-9")], pool()).map((t) => t.id)).toEqual(["FT-9"]);
    expect(outside([ref("FT-9")], null).map((t) => t.id)).toEqual(["FT-9"]);
    expect(relationOf("follow-up of Three quick repairs")).toBe("follow-up of");
    expect(relationOf("waits for A subtask of sorts")).toBe("waits for");
    expect(relationOf("backlog")).toBe("backlog");
  });
});

describe("the Candidates page", () => {
  /** open mounts the page on a server that drops a task from the pool once it is added or hidden. */
  const open = async (o: MessageInitShape<typeof GetCandidatesResponseSchema> = {}) => {
    caller.value = create(CallerSchema, { local: true });
    const gone = new Set<string>();
    const get = vi.spyOn(api.day, "getCandidates").mockImplementation((async () => {
      const all = pool(o);
      const hidden = all.candidates.filter((c) => gone.has(c.task!.id) && mark.mock.calls.some(([m]) => m.task === c.task!.id));
      return { ...all, candidates: all.candidates.filter((c) => !gone.has(c.task!.id)), hidden: [...all.hidden, ...hidden] };
    }) as never);
    const editNow = vi.spyOn(api.now, "editNow").mockImplementation((async (r: { edit: { task: string } }) => (gone.add(r.edit.task), {})) as never);
    const mark = vi.spyOn(api.day, "markCandidate").mockImplementation((async (r: { task: string }) => void gone.add(r.task)) as never);
    vi.spyOn(api.events, "follow").mockResolvedValue({ sources: [] } as never);
    const root = mount(<CandidatesView project={P} />);
    await settled();
    return { root, get, editNow, mark, gone };
  };

  it("puts every row's key where the shared layout looks for it", async () => {
    const { root } = await open();
    for (const id of tasks(root)) expect(rowOf(root, id!).querySelector(":scope > .keys > .act"), id!).not.toBeNull();
  });

  it("keeps an added task in its place as In Now, with the focus on it", async () => {
    const { root, get, editNow, gone } = await open();
    expect(get).toHaveBeenCalledWith({ project: P, query: "" });
    expect(root.querySelector("h1")!.textContent).toBe("Candidates");

    const add = labelled(root, "Add FT-40 to Now");
    add.focus();
    add.click();
    await settled();

    expect(editNow).toHaveBeenCalledWith({ project: P, edit: { task: "FT-40", change: { case: "added", value: { task: "FT-40" } } } });
    expect(get).toHaveBeenCalledTimes(2);
    expect(tasks(root)).toEqual(["FT-2", "FT-40", "FT-41", "FT-7"]);
    expect(rowOf(root, "FT-40").querySelector(".act")!.textContent).toBe("In Now");
    expect(rowOf(root, "FT-40").querySelector("input, button")).toBeNull();
    expect(document.activeElement).toBe(rowOf(root, "FT-40").querySelector(".in"));
    expect(q("[data-said]", root).textContent).toContain("FT-40 is in Now.");

    // still there after another device's change, and a row like any other once it left Now
    dayChanged.value++;
    await settled();
    expect(rowOf(root, "FT-40").textContent).toContain("In Now");
    gone.clear();
    dayChanged.value++;
    await settled();
    expect(labelled(root, "Add FT-40 to Now")).not.toBeNull();

    // a filter starts the list anew
    labelled(root, "Add FT-40 to Now").click();
    await settled();
    button(root, "High priority").click();
    await settled();
    expect(tasks(root)).toEqual([]);
    expect(root.textContent).toContain("No candidate here");
  });

  it("hides a task from its menu, and brings it back", async () => {
    const { root, mark } = await open();
    await choose(root, "FT-41", "Not a candidate");
    expect(mark).toHaveBeenCalledWith({ project: P, task: "FT-41", hidden: true });
    expect(tasks(root)).toEqual(["FT-2", "FT-40", "FT-7"]);
    // its row went to the fold, so the next one takes the focus
    expect(rowOf(root, "FT-7").contains(document.activeElement)).toBe(true);

    button(q("[data-said]", root), "Bring back").click();
    await settled();
    labelled(root, "Bring back FT-50").click();
    await settled();
    expect(mark.mock.calls.slice(1).map((c) => c[0])).toEqual([
      { project: P, task: "FT-41", hidden: false },
      { project: P, task: "FT-50", hidden: false },
    ]);
  });

  it("says under its row why a task was refused, and the row stays", async () => {
    const { root, get, editNow } = await open();
    editNow.mockRejectedValueOnce(new Error("the Day is past\nfix: reload"));
    labelled(root, "Add FT-40 to Now").click();
    await settled();
    expect(rowOf(root, "FT-40").querySelector('[role="alert"]')!.textContent).toBe("the Day is past reload");
    expect(labelled(root, "Add FT-40 to Now")).not.toBeNull();
    expect(q("[data-said]", root)).toBeNull();
    expect(get).toHaveBeenCalledTimes(1);
  });

  it("says at the foot that a task could not be brought back, and lets it be tried again", async () => {
    const { root, mark } = await open();
    await choose(root, "FT-41", "Not a candidate");
    mark.mockRejectedValueOnce(new Error("the daemon is away"));
    button(q("[data-said]", root), "Bring back").click();
    await settled();
    const alert = q('[role="alert"]', root);
    expect(alert.textContent).toBe("FT-41: the daemon is away");
    expect(alert.closest("details")).toBeNull();
    expect(q("[data-said]", root).textContent).toContain("FT-41 is still marked.");

    button(q("[data-said]", root), "Bring back").click();
    await settled();
    expect(mark).toHaveBeenLastCalledWith({ project: P, task: "FT-41", hidden: false });
    expect(q('[role="alert"]', root)).toBeNull();
    expect(q("[data-said]", root).textContent).toContain("FT-41 is a candidate again.");
  });

  it("adds what is ticked and on the screen, in order, and keeps the tick of one refused", async () => {
    const { root, get, editNow } = await open();
    expect(q("[data-picked]", root)).toBeNull();
    for (const id of ["FT-7", "FT-40", "FT-2"]) box(root, id).click();
    await settled();
    expect(q("[data-picked] p", root).textContent).toBe("3 selected");

    // a row a filter hides is not counted, and is ticked when it comes back
    button(root, "High priority").click();
    await settled();
    expect(q("[data-picked] p", root).textContent).toBe("1 selected");
    button(root, "All").click();
    await settled();
    expect(q("[data-picked] p", root).textContent).toBe("3 selected");

    const reads = get.mock.calls.length;
    let answer = () => {};
    editNow.mockImplementationOnce((() => new Promise((r) => (answer = () => r({})))) as never);
    editNow.mockRejectedValueOnce(new Error("no such task"));
    button(root, "Add to Now").click();
    await settled();
    // one call at a time, and nothing else starts meanwhile
    button(root, "Working").click();
    labelled(root, "Add FT-41 to Now").click();
    await settled();
    expect(editNow).toHaveBeenCalledTimes(1);
    answer();
    await settled();

    expect(editNow.mock.calls.map((c) => (c[0] as { edit: { task: string } }).edit.task)).toEqual(["FT-2", "FT-40", "FT-7"]);
    expect(get).toHaveBeenCalledTimes(reads + 1);
    expect(q("[data-said]", root).textContent).toContain("2 tasks are in Now.");
    expect(root.querySelectorAll('[role="alert"]')).toHaveLength(1);
    expect(q('[role="alert"]', root).textContent).toBe("FT-40: no such task");
    expect(q("[data-picked] p", root).textContent).toBe("1 selected");
    expect(box(root, "FT-40").checked).toBe(true);
  });

  it("marks several as not candidates, and brings them back at once", async () => {
    const { root, mark } = await open();
    for (const id of ["FT-2", "FT-40"]) box(root, id).click();
    await settled();
    button(root, "Not candidates").click();
    await settled();
    expect(mark.mock.calls.map((c) => c[0].task)).toEqual(["FT-2", "FT-40"]);
    expect(q("[data-picked]", root)).toBeNull();
    expect(q("[data-said]", root).textContent).toContain("2 tasks are not candidates.");
    button(q("[data-said]", root), "Bring back").click();
    await settled();
    expect(mark.mock.calls.slice(2).map((c) => [c[0].task, c[0].hidden])).toEqual([
      ["FT-2", false],
      ["FT-40", false],
    ]);
  });

  it("asks for a filter's own word past the limit, and shows no hidden task there", async () => {
    const { root, get } = await open({ more: 12 });
    expect(root.textContent).toContain("and 12 more: search to find them");
    get.mockImplementation((async ({ query }: { query: string }) => {
      if (query === "urgent") return pool({ candidates: [candidate("FT-60", "Past the limit", "backlog", "backlog", { priority: "urgent" })], hidden: [] });
      if (query === "high") return pool({ candidates: [candidate("FT-50", "Someday", "backlog", "backlog", { priority: "high", hidden: true })], hidden: [] });
      return pool({ more: 12 });
    }) as never);
    button(root, "High priority").click();
    await settled();
    expect(get.mock.calls.slice(1).map((c) => c[0].query)).toEqual(["", "urgent", "high"]);
    expect(tasks(root)).toEqual(["FT-40", "FT-60"]);
    expect(root.textContent).not.toContain("12 more");
    expect(q('[data-block="hidden"] summary', root).textContent).toBe("1 not candidates");
  });

  it("drops an answer that a newer read overtook", async () => {
    const { root, get } = await open();
    let late = (_: unknown) => {};
    get.mockImplementationOnce((() => new Promise((r) => (late = r))) as never);
    dayChanged.value++;
    await settled();
    dayChanged.value++;
    await settled();
    late(pool({ candidates: [] }));
    await settled();
    expect(tasks(root)).toEqual(["FT-2", "FT-40", "FT-41", "FT-7"]);
  });

  it("offers a read-only device no control", async () => {
    caller.value = create(CallerSchema, { procedures: [procs.candidates] });
    vi.spyOn(api.day, "getCandidates").mockResolvedValue(pool() as never);
    const root = mount(<CandidatesView project={P} />);
    await settled();
    expect(tasks(root)).toHaveLength(4);
    expect(root.querySelector("li button, li input")).toBeNull();
    expect(q('[data-block="board"]', root)).toBeNull();
  });

  it("searches the pool as typed, and the tracker only when asked", async () => {
    const { root, get } = await open();
    const find = vi.spyOn(api.tasks, "findTasks").mockResolvedValue({ tasks: [ref("FT-90", "Not in the pool")] } as never);

    const input = root.querySelector('input[role="searchbox"]') as HTMLInputElement;
    input.value = "flag";
    input.dispatchEvent(new Event("input", { bubbles: true }));
    // the search waits for the typing to pause
    await vi.waitFor(() => expect(get).toHaveBeenLastCalledWith({ project: P, query: "flag" }), LONG);
    await settled();
    expect(find).not.toHaveBeenCalled();

    (root.querySelector("form") as HTMLFormElement).dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    await settled();

    expect(find).toHaveBeenCalledWith({ project: P, query: "flag", tracker: true });
    expect(root.querySelector('[data-block="outside"]')!.textContent).toContain("Not in the pool");

    // the pool never lists it, so its own row says that it was added
    labelled(root, "Add FT-90 to Now").click();
    await settled();
    expect(rowOf(root, "FT-90").querySelector(".act")!.textContent).toBe("In Now");
    expect(document.activeElement).toBe(rowOf(root, "FT-90").querySelector(".in"));
  });

  it("shows a task the tracker knew by its id, nothing for an id it has not, and a tracker that failed", async () => {
    const { root, get } = await open();
    const find = vi.spyOn(api.tasks, "findTasks").mockResolvedValueOnce({ tasks: [ref("FT-99", "By its id")] } as never);
    const input = root.querySelector('input[role="searchbox"]') as HTMLInputElement;
    input.value = "FT-99";
    input.dispatchEvent(new Event("input", { bubbles: true }));
    // the pool's own search first, whose answer draws the page anew
    await vi.waitFor(() => expect(get).toHaveBeenLastCalledWith({ project: P, query: "FT-99" }), LONG);
    await settled();
    const ask = async () => {
      (root.querySelector("form") as HTMLFormElement).dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
      await settled();
    };
    await ask();
    await vi.waitFor(() => expect(q('[data-block="outside"]', root)?.textContent).toContain("By its id"), LONG);
    find.mockResolvedValueOnce({ tasks: [] } as never);
    await ask();
    await vi.waitFor(() => expect(q('[data-block="outside"]', root)).toBeNull(), LONG);
    find.mockRejectedValueOnce(new Error("rate limited"));
    await ask();
    await vi.waitFor(() => expect(root.textContent).toContain("The tracker was not searched: rate limited"), LONG);
  });

  it("reads the board only once its fold is opened, and the pool again when a mark is recorded", async () => {
    const { root, get } = await open();
    const board = vi.spyOn(api.board, "getBoard").mockResolvedValue({} as never);
    // an event also has the runs read again, which this test does not look at
    vi.spyOn(api.runs, "getRunStatus").mockResolvedValue({ runs: [] } as never);

    const fold = root.querySelector('[data-block="board"] details') as HTMLDetailsElement;
    expect(fold.querySelector("summary")!.textContent).toBe("Everything on the board");
    await new Promise((r) => setTimeout(r, 350));
    expect(board).not.toHaveBeenCalled();

    fold.open = true;
    fold.dispatchEvent(new Event("toggle"));
    await vi.waitFor(() => expect(board).toHaveBeenCalled(), LONG);

    const before = dayChanged.value;
    onEvent(create(EventSchema, { kind: "candidate_marked" }));
    await vi.waitFor(() => expect(dayChanged.value).toBe(before + 1), LONG);
    await settled();
    expect(get).toHaveBeenCalledTimes(2);
  });

  it("has the tracker read once when the saved pool is old or was never read, and again when asked", async () => {
    caller.value = create(CallerSchema, { local: true });
    const old = pool({ readAt: timestampFromDate(new Date(Date.now() - POOL_STALE_MS - 1000)), candidates: [] });
    const get = vi.spyOn(api.day, "getCandidates").mockResolvedValueOnce(old as never).mockResolvedValue(pool() as never);
    const board = vi.spyOn(api.board, "getBoard").mockResolvedValue({} as never);
    vi.spyOn(api.events, "follow").mockResolvedValue({ sources: [] } as never);

    const root = mount(<CandidatesView project={P} />);
    await settled();

    // the full read saves the tracker's backlog, and the pool is read again after it
    expect(board).toHaveBeenCalledTimes(1);
    expect(board.mock.calls[0][0]).toMatchObject({ project: P });
    expect(get).toHaveBeenCalledTimes(2);
    expect(root.querySelectorAll('[data-block="candidates"] li').length).toBe(4);

    button(root, "Read the tracker again").click();
    await settled();
    expect(board).toHaveBeenCalledTimes(2);
    expect(get).toHaveBeenCalledTimes(3);

    expect(stale(pool({ readAt: undefined }))).toBe(true);
    expect(stale(pool())).toBe(false);
  });
});
