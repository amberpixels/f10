import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { timestampFromDate, timestampNow } from "@bufbuild/protobuf/wkt";
import { render } from "preact";
import { afterEach, describe, expect, it, vi } from "vitest";

import { PrRefSchema, ProgressSchema } from "../../../gen/f10/v1/board_pb";
import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import { CandidateWhySchema, DayCandidateSchema, GetCandidatesResponseSchema } from "../../../gen/f10/v1/day_pb";
import { EventSchema } from "../../../gen/f10/v1/events_pb";
import { TaskRefSchema } from "../../../gen/f10/v1/tasks_pb";
import { landing, placeOf } from "../app";
import { caller } from "../session";
import { api, dayChanged, following, onEvent, setProject } from "../store";
import { CandidatesList, CandidatesView, outside, POOL_STALE_MS, relationOf, stale, type CandidateActions } from "./Candidates";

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
      candidate("FT-7", "Old idea", "removed", "removed from Today", { removed: true, reason: "not this week" }),
    ],
    more: 12,
    readAt: timestampNow(),
    hidden: [candidate("FT-50", "Someday", "backlog", "backlog", { hidden: true })],
    notes: ["no open task is in the status Selected"],
    ...o,
  });

const button = (root: Element, text: string, at = 0) =>
  [...root.querySelectorAll("button")].filter((b) => b.textContent === text)[at] as HTMLButtonElement;

afterEach(() => {
  for (const r of roots.splice(0)) render(null, r);
  document.body.innerHTML = "";
  vi.restoreAllMocks();
  caller.value = null;
  // no page is up between tests, so nothing is left for the daemon to follow
  following.value = "";
});

describe("the candidates", () => {
  it("lists each task with why it is there, and the hidden ones in a fold", () => {
    const root = mount(<CandidatesList res={pool()} project={P} query="" found={[]} />);
    const rows = [...root.querySelectorAll('[data-block="candidates"] > li')];

    expect(rows.map((r) => r.getAttribute("data-task"))).toEqual(["FT-2", "FT-40", "FT-41", "FT-7"]);
    expect(rows[0].textContent).toContain("open PR");
    expect(rows[0].textContent).toContain("checks green");
    expect(rows[1].textContent).toContain("backlog");
    expect(rows[1].textContent).toContain("high");
    // a related task names the open task it is tied to, as a link
    expect(rows[2].querySelector(".candidate-why")!.textContent).toContain("follow-up of Three quick repairs");
    expect(rows[2].querySelector(".candidate-why a")!.getAttribute("href")).toContain("FT-2");
    expect(rows[3].textContent).toContain("removed from Today: not this week");

    expect(root.textContent).toContain("and 12 more: search to find them");
    expect(root.querySelector("[data-note]")!.textContent).toBe("no open task is in the status Selected");

    const fold = root.querySelector('[data-block="hidden"]') as HTMLDetailsElement;
    expect(fold.open).toBe(false);
    expect(fold.querySelector("summary")!.textContent).toBe("1 not candidates");
    // with no actions nothing can be changed
    expect(root.querySelector("button")).toBeNull();
  });

  it("calls one action per button", () => {
    const calls: unknown[][] = [];
    const actions: CandidateActions = {
      add: (task, must) => void calls.push(["add", task, must]),
      hide: (task, hidden) => void calls.push(["hide", task, hidden]),
    };
    const found = [ref("FT-90", "Not in the pool"), ref("ft-40", "Rename the flag")];
    const root = mount(<CandidatesList res={pool()} project={P} query="" found={found} actions={actions} />);

    button(root, "Add to Today").click();
    button(root, "Must do today", 1).click();
    button(root, "Not a candidate", 1).click();
    button(root, "Bring back").click();
    // a task the search found outside the pool is added the same way
    const off = root.querySelector('[data-block="outside"]')!;
    expect(off.textContent).toContain("Not in the pool");
    expect(off.textContent).not.toContain("Rename the flag");
    button(off, "Add to Today").click();

    expect(calls).toEqual([
      ["add", "FT-2", false],
      ["add", "FT-40", true],
      ["hide", "FT-40", true],
      ["hide", "FT-50", false],
      ["add", "FT-90", false],
    ]);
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
  const open = async () => {
    caller.value = create(CallerSchema, { local: true });
    const get = vi.spyOn(api.day, "getCandidates").mockResolvedValue(pool() as never);
    vi.spyOn(api.events, "follow").mockResolvedValue({ sources: [] } as never);
    const root = mount(<CandidatesView project={P} />);
    await tick();
    await tick();
    return { root, get };
  };

  it("reads the pool, adds a task to Today in one step and reads the pool again", async () => {
    const { root, get } = await open();
    const editDay = vi.spyOn(api.day, "editDay").mockResolvedValue({} as never);

    expect(get).toHaveBeenCalledWith({ project: P, query: "" });
    expect(root.querySelector("h2, h1")!.textContent).toContain("Candidates");

    button(root, "Must do today", 1).click();
    await tick();
    await tick();

    expect(editDay).toHaveBeenCalledWith({
      project: P,
      edit: { task: "FT-40", change: { case: "added", value: { task: "FT-40", must: true } } },
    });
    expect(get).toHaveBeenCalledTimes(2);
    expect(root.querySelector("[data-said]")!.textContent).toContain("FT-40 is in Today, as one that must be done.");
  });

  it("hides a task and brings one back, with nothing sent to the tracker", async () => {
    const { root, get } = await open();
    const mark = vi.spyOn(api.day, "markCandidate").mockResolvedValue({} as never);

    button(root, "Not a candidate").click();
    await tick();
    button(root, "Bring back").click();
    await tick();
    await tick();

    expect(mark.mock.calls.map((c) => c[0])).toEqual([
      { project: P, task: "FT-2", hidden: true },
      { project: P, task: "FT-50", hidden: false },
    ]);
    expect(get).toHaveBeenCalledTimes(3);
  });

  it("searches the pool as typed, and the tracker only when asked", async () => {
    const { root, get } = await open();
    const find = vi.spyOn(api.tasks, "findTasks").mockResolvedValue({ tasks: [ref("FT-90", "Not in the pool")] } as never);

    const input = root.querySelector('input[type="search"]') as HTMLInputElement;
    input.value = "flag";
    input.dispatchEvent(new Event("input", { bubbles: true }));
    await new Promise((r) => setTimeout(r, 350));

    expect(get).toHaveBeenLastCalledWith({ project: P, query: "flag" });
    expect(find).not.toHaveBeenCalled();

    (root.querySelector("form") as HTMLFormElement).dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    await tick();
    await tick();

    expect(find).toHaveBeenCalledWith({ project: P, query: "flag", tracker: true });
    expect(root.querySelector('[data-block="outside"]')!.textContent).toContain("Not in the pool");
  });

  it("reads the board only once its fold is opened, and the pool again when a mark is recorded", async () => {
    const { root, get } = await open();
    const board = vi.spyOn(api.board, "getBoard").mockResolvedValue({} as never);
    // an event also has the runs read again, which this test does not look at
    vi.spyOn(api.runs, "getRunStatus").mockResolvedValue({ runs: [] } as never);

    const fold = root.querySelector('[data-block="board"]') as HTMLDetailsElement;
    expect(fold.querySelector("summary")!.textContent).toBe("Everything on the board");
    await new Promise((r) => setTimeout(r, 350));
    expect(board).not.toHaveBeenCalled();

    fold.open = true;
    fold.dispatchEvent(new Event("toggle"));
    await new Promise((r) => setTimeout(r, 350));
    expect(board).toHaveBeenCalled();

    const before = dayChanged.value;
    onEvent(create(EventSchema, { kind: "candidate_marked" }));
    await new Promise((r) => setTimeout(r, 1500));
    expect(dayChanged.value).toBe(before + 1);
    expect(get).toHaveBeenCalledTimes(2);
  });

  it("has the tracker read once when the saved pool is old or was never read, and again when asked", async () => {
    caller.value = create(CallerSchema, { local: true });
    const old = pool({ readAt: timestampFromDate(new Date(Date.now() - POOL_STALE_MS - 1000)), candidates: [] });
    const get = vi.spyOn(api.day, "getCandidates").mockResolvedValueOnce(old as never).mockResolvedValue(pool() as never);
    const board = vi.spyOn(api.board, "getBoard").mockResolvedValue({} as never);
    vi.spyOn(api.events, "follow").mockResolvedValue({ sources: [] } as never);

    const root = mount(<CandidatesView project={P} />);
    await new Promise((r) => setTimeout(r, 30));

    // the full read saves the tracker's backlog, and the pool is read again after it
    expect(board).toHaveBeenCalledTimes(1);
    expect(board.mock.calls[0][0]).toMatchObject({ project: P });
    expect(get).toHaveBeenCalledTimes(2);
    expect(root.querySelectorAll('[data-block="candidates"] > li').length).toBe(4);

    button(root, "Read the tracker again").click();
    await new Promise((r) => setTimeout(r, 30));
    expect(board).toHaveBeenCalledTimes(2);
    expect(get).toHaveBeenCalledTimes(3);

    expect(stale(pool({ readAt: undefined }))).toBe(true);
    expect(stale(pool())).toBe(false);
  });

  it("has the home's address and is where the dashboard lands", () => {
    caller.value = create(CallerSchema, { local: true });
    setProject(P);
    expect(landing()).toBe("/project");
    expect(placeOf("/candidates")).toBe("/candidates");
    expect(placeOf("/project")).toBe("/project");
  });
});
