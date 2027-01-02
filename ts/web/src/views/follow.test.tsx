import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { render } from "preact";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { BoardFreshness, BoardSchema, BoardTaskSchema, PrRefSchema, RowSchema, WhereSchema } from "../../../gen/f10/v1/board_pb";
import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import { DayTaskSchema, DayTaskState } from "../../../gen/f10/v1/day_pb";
import { EventSchema, FollowedSourceSchema } from "../../../gen/f10/v1/events_pb";
import { TaskRefSchema } from "../../../gen/f10/v1/tasks_pb";
import { clockTime } from "../format";
import { nowOf } from "../nowOf";
import { caller, forgetToken } from "../session";
import { api, boardChanged, follow, FOLLOW_MS, onEvent, setProject, sources, start } from "../store";
import { known, knowing } from "../testing";
import { SourceNotice, sourceLine } from "./common";
import { NowView } from "./Now";
import { Home } from "./Home";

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

const tick = () => new Promise((r) => setTimeout(r));
const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));

function visibility(state: "visible" | "hidden") {
  Object.defineProperty(document, "visibilityState", { value: state, configurable: true });
  document.dispatchEvent(new Event("visibilitychange"));
}

const row = (id: string, title: string, stage: string, pr = 0) =>
  create(RowSchema, {
    key: id,
    task: create(BoardTaskSchema, { ref: create(TaskRefSchema, { id, title }) }),
    stage,
    where: create(WhereSchema, {
      pr: pr ? create(PrRefSchema, { number: pr, title: `Request for ${title}`, url: `https://example.com/pull/${pr}`, checks: "green" }) : undefined,
    }),
  });

const anHourAgo = () => timestampFromDate(new Date(Date.now() - 60 * 60 * 1000));

const answering = () => [
  create(FollowedSourceSchema, { name: "host", answeredAt: timestampFromDate(new Date()) }),
  create(FollowedSourceSchema, { name: "tracker", answeredAt: timestampFromDate(new Date()) }),
];

afterEach(() => {
  // unmounted, so a page of one test does not read on a change made in the next
  for (const root of roots.splice(0)) render(null, root);
  vi.restoreAllMocks();
  vi.useRealTimers();
  document.body.innerHTML = "";
  forgetToken();
  sources.value = [];
  setProject("");
  visibility("visible");
});

describe("a page saying it is open", () => {
  it("calls while it is visible and a project is followed, and never otherwise", async () => {
    caller.value = create(CallerSchema, { local: true });
    const call = vi.spyOn(api.events, "follow").mockResolvedValue({ sources: answering() } as never);

    await follow();
    expect(call).not.toHaveBeenCalled();

    setProject(P);
    await follow();
    expect(call.mock.calls.map((c) => c[0])).toEqual([{ project: P }]);
    expect(sources.value.map((s) => s.name)).toEqual(["host", "tracker"]);

    visibility("hidden");
    await follow();
    expect(call).toHaveBeenCalledTimes(1);
  });

  it("is not sent by a device that may not follow", async () => {
    caller.value = create(CallerSchema, { procedures: [] });
    const call = vi.spyOn(api.events, "follow").mockResolvedValue({ sources: [] } as never);

    setProject(P);
    await follow();
    expect(call).not.toHaveBeenCalled();
  });

  it("is repeated at the interval, stops while hidden and resumes at once on return", async () => {
    vi.useFakeTimers();
    caller.value = create(CallerSchema, { local: true });
    vi.spyOn(api.runs, "getRunStatus").mockResolvedValue({ runs: [] } as never);
    vi.spyOn(api.asks, "listAsks").mockResolvedValue({ open: [], answered: [] } as never);
    vi.spyOn(api.projects, "listProjects").mockResolvedValue({ projects: [] } as never);
    vi.spyOn(api.events, "watchEvents").mockImplementation((async function* (_req: unknown, opts: { signal: AbortSignal }) {
      await new Promise((r) => opts.signal.addEventListener("abort", r));
    }) as never);
    const call = vi.spyOn(api.events, "follow").mockResolvedValue({ sources: answering() } as never);

    const stop = start();
    await vi.advanceTimersByTimeAsync(3 * FOLLOW_MS);
    expect(call).not.toHaveBeenCalled();

    setProject(P);
    await vi.advanceTimersByTimeAsync(0);
    expect(call).toHaveBeenCalledTimes(1);

    await vi.advanceTimersByTimeAsync(2 * FOLLOW_MS);
    expect(call).toHaveBeenCalledTimes(3);

    visibility("hidden");
    await vi.advanceTimersByTimeAsync(5 * FOLLOW_MS);
    expect(call).toHaveBeenCalledTimes(3);

    visibility("visible");
    await vi.advanceTimersByTimeAsync(0);
    expect(call).toHaveBeenCalledTimes(4);

    stop();
    await vi.advanceTimersByTimeAsync(5 * FOLLOW_MS);
    expect(call).toHaveBeenCalledTimes(4);
  });
});

describe("a change the daemon recorded", () => {
  it("counts once for a burst of rows, and not for a row of another kind", async () => {
    vi.useFakeTimers();
    vi.spyOn(api.runs, "getRunStatus").mockResolvedValue({ runs: [] } as never);
    const before = boardChanged.value;

    onEvent(create(EventSchema, { kind: "committed" }));
    await vi.advanceTimersByTimeAsync(1500);
    expect(boardChanged.value).toBe(before);

    for (const kind of ["request_changed", "request_changed", "task_status_changed", "task_size_set", "watch_reported"]) {
      onEvent(create(EventSchema, { kind }));
    }
    await vi.advanceTimersByTimeAsync(1500);
    expect(boardChanged.value).toBe(before + 1);
  });

  it("turns a card on the home merged with no reload and no full read", async () => {
    caller.value = create(CallerSchema, { local: true });
    vi.spyOn(api.events, "follow").mockResolvedValue({ sources: answering() } as never);
    const open = create(BoardSchema, { rows: [row("FT-2", "Three quick repairs", "in review", 34)] });
    const merged = create(BoardSchema, { rows: [row("FT-2", "Three quick repairs", "merged", 34)] });
    const getBoard = vi.spyOn(api.board, "getBoard").mockResolvedValue({ board: open, saved: true } as never);

    const root = mount(<Home project={P} />);
    await wait(350);
    await tick();
    expect(root.querySelector(".f-row .m")!.textContent).toBe("In review");

    const opened = getBoard.mock.calls.length;
    getBoard.mockResolvedValue({ board: merged, saved: true } as never);
    boardChanged.value++;
    await tick();
    await tick();

    expect(getBoard.mock.calls.length).toBe(opened + 1);
    expect(getBoard.mock.calls[opened][0]).toMatchObject({ project: P, freshness: BoardFreshness.SAVED });
    expect(root.querySelector(".f-row .m")!.textContent).toBe("Merged");
  });

  it("reads Now again with no host check, and the page asks the host at no interval of its own", async () => {
    caller.value = create(CallerSchema, { local: true });
    vi.spyOn(api.events, "follow").mockResolvedValue({ sources: answering() } as never);
    const now = nowOf({
      tasks: [create(DayTaskSchema, { task: create(TaskRefSchema, { id: "FT-2", title: "Three quick repairs" }), state: DayTaskState.PLANNED })],
    });
    const getNow = vi.spyOn(api.now, "getNow").mockResolvedValue({ now } as never);

    mount(<NowView project={P} />);
    await tick();
    await tick();
    expect(getNow.mock.calls.map((c) => c[0])).toEqual([{ project: P, check: true }]);

    vi.useFakeTimers();
    await vi.advanceTimersByTimeAsync(5 * 60_000);
    vi.useRealTimers();
    expect(getNow).toHaveBeenCalledTimes(1);

    boardChanged.value++;
    await tick();
    await tick();
    expect(getNow.mock.calls.length).toBe(2);
    expect(getNow.mock.calls[1][0]).toEqual({ project: P, check: false });
  });
});

describe("a source that failed", () => {
  it("names a rate limit once at the top, with when reading resumes", () => {
    const until = timestampFromDate(new Date(Date.now() + 10 * 60 * 1000));
    const limited = create(FollowedSourceSchema, { name: "host", answeredAt: anHourAgo(), error: "API rate limit exceeded", limitedUntil: until });
    sources.value = [limited, create(FollowedSourceSchema, { name: "tracker", answeredAt: timestampFromDate(new Date()) })];

    expect(sourceLine(limited)).toBe(`The host is rate limited until ${clockTime(until)}. Showing what it said 1 h ago.`);

    const root = mount(<SourceNotice />);
    expect(root.querySelectorAll(".f-notice").length).toBe(1);
    expect(root.textContent).toContain("rate limited");
  });

  it("says that a source which did not answer is read again", () => {
    const slow = create(FollowedSourceSchema, { name: "host", answeredAt: anHourAgo(), error: "reading pull requests: gh did not answer in time" });
    expect(sourceLine(slow)).toBe("The host was not read: reading pull requests: gh did not answer in time. Showing what it said 1 h ago. It is read again by itself.");
  });

  it("is said once on Now, and no longer once the source recovered", async () => {
    caller.value = create(CallerSchema, { local: true });
    const now = nowOf({}, { checkedAt: anHourAgo(), checkError: "gh did not answer in time" });
    vi.spyOn(api.now, "getNow").mockResolvedValue({ now } as never);

    // with no followed source, the listing's own error is all there is
    const root = mount(<NowView project={P} />);
    await tick();
    await tick();
    const notices = () => [...root.querySelectorAll(".f-notice")].map((n) => n.textContent);
    expect(notices()).toEqual(["The host was not read: gh did not answer in time. Reload the page later to read it again."]);

    // a source asked while the first read still runs knows nothing yet
    sources.value = [create(FollowedSourceSchema, { name: "host" })];
    await tick();
    expect(notices()).toEqual(["The host was not read: gh did not answer in time. It is read again by itself."]);

    // nor does one whose last answer is the one the listing already counts
    sources.value = [create(FollowedSourceSchema, { name: "host", answeredAt: now.checkedAt })];
    await tick();
    expect(notices()).toEqual(["The host was not read: gh did not answer in time. It is read again by itself."]);

    sources.value = [create(FollowedSourceSchema, { name: "host", error: "gh did not answer in time" })];
    await tick();
    expect(notices()).toEqual(["The host was not read: gh did not answer in time. It has not been read yet. It is read again by itself."]);

    sources.value = answering();
    await tick();
    expect(notices()).toEqual([]);
  });

  it("shows nothing while every source answers", () => {
    sources.value = answering();

    const root = mount(<SourceNotice />);
    expect(root.querySelector(".f-notice")).toBeNull();
  });
});
