import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { render } from "preact";
import { afterEach, describe, expect, it, vi } from "vitest";

import { BoardFreshness, BoardSchema, BoardTaskSchema, PrRefSchema, RowSchema, WhereSchema } from "../../../gen/f10/v1/board_pb";
import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import { DaySchema, DayTaskSchema, DayTaskState } from "../../../gen/f10/v1/day_pb";
import { EventSchema, FollowedSourceSchema } from "../../../gen/f10/v1/events_pb";
import { TaskRefSchema } from "../../../gen/f10/v1/tasks_pb";
import { clockTime } from "../format";
import { caller, forgetToken } from "../session";
import { api, boardChanged, follow, FOLLOW_MS, following, onEvent, setProject, sources, start } from "../store";
import { SourceNotice, sourceLine } from "./common";
import { DayView } from "./Day";
import { Home, RowCard } from "./Home";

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
  following.value = "";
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

    following.value = P;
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

    following.value = P;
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

    following.value = P;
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

    for (const kind of ["request_changed", "request_changed", "task_status_changed", "watch_reported"]) {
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
    expect(following.value).toBe(P);
    expect(root.querySelector(".row-card .tag")!.textContent).toBe("in review");

    const opened = getBoard.mock.calls.length;
    getBoard.mockResolvedValue({ board: merged, saved: true } as never);
    boardChanged.value++;
    await tick();
    await tick();

    expect(getBoard.mock.calls.length).toBe(opened + 1);
    expect(getBoard.mock.calls[opened][0]).toMatchObject({ project: P, freshness: BoardFreshness.SAVED });
    expect(root.querySelector(".row-card .tag")!.textContent).toBe("merged");
  });

  it("reads an open Day again with no host check, and the Day asks the host at no interval of its own", async () => {
    caller.value = create(CallerSchema, { local: true });
    vi.spyOn(api.events, "follow").mockResolvedValue({ sources: answering() } as never);
    const day = create(DaySchema, {
      date: "2026-12-29",
      saved: true,
      editable: true,
      tasks: [create(DayTaskSchema, { task: create(TaskRefSchema, { id: "FT-2", title: "Three quick repairs" }), state: DayTaskState.PLANNED })],
    });
    const getDay = vi.spyOn(api.day, "getDay").mockResolvedValue({ day } as never);

    mount(<DayView project={P} date="2026-12-29" />);
    await tick();
    await tick();
    expect(getDay.mock.calls.map((c) => c[0])).toEqual([{ project: P, date: "2026-12-29", check: true }]);

    vi.useFakeTimers();
    await vi.advanceTimersByTimeAsync(5 * 60_000);
    vi.useRealTimers();
    expect(getDay).toHaveBeenCalledTimes(1);

    boardChanged.value++;
    await tick();
    await tick();
    expect(getDay.mock.calls.length).toBe(2);
    expect(getDay.mock.calls[1][0]).toEqual({ project: P, date: "2026-12-29", check: false });
  });
});

describe("how fresh a card is", () => {
  it("is said on a card with a request while the host is failing, and not on one without", () => {
    sources.value = [
      create(FollowedSourceSchema, { name: "host", answeredAt: anHourAgo(), error: "gh: HTTP 502" }),
      create(FollowedSourceSchema, { name: "tracker", answeredAt: timestampFromDate(new Date()) }),
    ];

    const withRequest = mount(<RowCard row={row("FT-2", "Three quick repairs", "in review", 34)} project={P} />);
    expect(withRequest.querySelector(".stale")!.textContent).toBe("request read 1h ago");

    const without = mount(<RowCard row={row("FT-3", "A home page per project", "planned")} project={P} />);
    expect(without.querySelector(".stale")).toBeNull();
  });

  it("is said of a status while the tracker is failing", () => {
    sources.value = [
      create(FollowedSourceSchema, { name: "host", answeredAt: timestampFromDate(new Date()) }),
      create(FollowedSourceSchema, { name: "tracker", error: "no answer" }),
    ];

    const root = mount(<RowCard row={row("FT-3", "A home page per project", "planned")} project={P} />);
    expect(root.querySelector(".stale")!.textContent).toBe("status not read yet");
  });

  it("names a rate limit once at the top, with when reading resumes", () => {
    const until = timestampFromDate(new Date(Date.now() + 10 * 60 * 1000));
    const limited = create(FollowedSourceSchema, { name: "host", answeredAt: anHourAgo(), error: "API rate limit exceeded", limitedUntil: until });
    sources.value = [limited, create(FollowedSourceSchema, { name: "tracker", answeredAt: timestampFromDate(new Date()) })];

    expect(sourceLine(limited)).toBe(`host rate limited · reading resumes at ${clockTime(until)} · last read 1h ago`);

    const root = mount(<SourceNotice />);
    expect(root.querySelectorAll(".source-notice").length).toBe(1);
    expect(root.textContent).toContain("rate limited");
  });

  it("shows nothing while every source answers", () => {
    sources.value = answering();

    const root = mount(
      <>
        <SourceNotice />
        <RowCard row={row("FT-2", "Three quick repairs", "in review", 34)} project={P} />
      </>,
    );
    expect(root.querySelector(".source-notice")).toBeNull();
    expect(root.querySelector(".stale")).toBeNull();
  });
});
