import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { render } from "preact";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { AskSchema } from "../../../gen/agents/v1/asks_pb";
import {
  ArtifactSchema,
  CardActionKind,
  CardActionSchema,
  CardFindingSchema,
  CardVerdictSchema,
  DemoSchema,
  FindingsRoundSchema,
  type TaskCard,
  TaskCardSchema,
} from "../../../gen/f10/v1/artifacts_pb";
import {
  ProgressSchema,
  BoardFreshness,
  BoardSchema,
  BoardTaskSchema,
  BundleMemberSchema,
  BundleSchema,
  PrRefSchema,
  ReviewFactsSchema,
  RowSchema,
  SignOffSchema,
  WhereSchema,
  WhoSchema,
} from "../../../gen/f10/v1/board_pb";
import { DayTaskSchema, DayTaskState } from "../../../gen/f10/v1/day_pb";
import { PrintedSchema } from "../../../gen/f10/v1/caller_pb";
import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import {
  GateSchema,
  GetRunStatusResponseSchema,
  RunSchema,
  type RunStatus,
  RunStatusSchema,
  ShipmentSchema,
  SubtaskSchema,
} from "../../../gen/f10/v1/runs_pb";
import { ServiceRunSchema, ServiceState } from "../../../gen/f10/v1/services_pb";
import { TaskRefSchema, TaskSchema } from "../../../gen/f10/v1/tasks_pb";
import { drafts } from "../agents/drafts";
import { P as procs } from "../api";
import { landing } from "../shell/pages";
import { nowOf } from "../nowOf";
import { caller, forgetToken, loopback, takeCode } from "../session";
import { api, homeOrder, nextTask, openAsks, projects, projectsRead, runs, setProject } from "../store";
import { askTitle } from "../notify";
import { known, knowing } from "../testing";
import { ArtifactView } from "./Artifact";
import { DemoView, nextHref } from "./Demo";
import { entries, HomeList, matches, orderOf, OTHERS_SHOWN, split } from "./Home";
import { TaskView } from "./Task";

const P = "/code/widgets";

beforeEach(() => knowing(known("widgets"), known("gadgets")));
const P_LIST_ASKS = procs.listAsks;

function mount(node: preact.ComponentChild) {
  const root = document.createElement("div");
  document.body.append(root);
  render(node, root);
  return root;
}

const tick = () => new Promise((r) => setTimeout(r));

const ref = (id: string, title = "") => create(TaskRefSchema, { id, title, url: `https://example.com/${id}` });

const row = (id: string, title: string, o: { mine?: boolean; stage?: string; person?: string; pr?: number } = {}) =>
  create(RowSchema, {
    key: id,
    task: create(BoardTaskSchema, { ref: ref(id, title) }),
    stage: o.stage ?? "building",
    mine: o.mine ?? false,
    who: create(WhoSchema, { person: o.person ?? "" }),
    where: create(WhereSchema, {
      pr: o.pr ? create(PrRefSchema, { number: o.pr, title: `Request for ${title}`, url: `https://example.com/pull/${o.pr}` }) : undefined,
    }),
  });

const board = create(BoardSchema, {
  rows: [
    row("FT-1", "Load the board at once", { person: "ben", pr: 31 }),
    row("FT-2", "Three quick repairs", { mine: true, stage: "in review", person: "ana", pr: 34 }),
    row("FT-3", "A home page per project", { mine: true, person: "ana" }),
    row("FT-4", "Tidy the picker", { person: "ben" }),
  ],
});

/** drawn is the tasks of a board's rows, in the order they stand. */
const drawn = (root: Element) => [...root.querySelectorAll<HTMLElement>(".f-row")].map((r) => r.dataset.task);

/** bare is the text a page shows outside the two reference components. */
function bare(root: Element): string {
  const copy = root.cloneNode(true) as Element;
  copy.querySelectorAll("[data-ref]").forEach((e) => e.remove());
  return copy.textContent ?? "";
}

const file = (kindName: string, name: string, title: string, o: { archived?: boolean; series?: string } = {}) =>
  create(ArtifactSchema, { kindName, name, title, archived: o.archived ?? false, series: o.series ?? "", modified: timestampFromDate(new Date()) });

const fullCard = create(TaskCardSchema, {
  task: ref("FT-2", "Three quick repairs"),
  stage: "in review",
  pr: create(PrRefSchema, { number: 34, title: "Repair three things", url: "https://example.com/pull/34", state: "open", checks: "green" }),
  review: create(ReviewFactsSchema, { approvals: 1, open: 2 }),
  earlierPrs: [create(PrRefSchema, { number: 30, title: "The first try", url: "https://example.com/pull/30" })],
  demo: create(DemoSchema, { report: file("demo", "report.html", "Demo report"), url: "https://example.com/demo" }),
  plan: file("plan", "FT-2", "Plan"),
  // as the daemon lists them: the current file of each kind, then the ones before it
  files: [
    { file: file("brief", "FT-2", "Debug brief"), name: "Debug brief", note: "Cause confirmed" },
    { file: file("plan", "FT-2", "Plan"), name: "Plan" },
    { file: file("plan", "archive/FT-2", "Plan (archived)", { archived: true }), name: "Earlier plan", earlier: true },
    { file: file("verdict", "1", "plan FT-2"), name: "Verdict", note: "Proceed with changes" },
    { file: file("findings", "1", "Review round 1"), name: "Review round 1", note: "2 findings" },
    { file: file("findings", "FT-2.1/1", "Review round 1", { archived: true, series: "FT-2.1" }), name: "Review round 1", earlier: true },
    { file: file("handoff", "FT-2", "Handoff"), name: "Handoff" },
    { file: file("demo", "report.html", "Demo report"), name: "Demo report" },
    { file: file("demo", "report.url", "Demo report (published url)"), name: "Published demo", url: "https://example.com/demo" },
  ],
  handoff: file("handoff", "FT-2", "Handoff"),
  verdicts: [
    create(CardVerdictSchema, {
      file: file("verdict", "1", "plan FT-2"),
      judged: "plan",
      verdict: "proceed with changes",
      reason: "one change folds in",
      done: "folded into plan",
    }),
  ],
  rounds: [
    create(FindingsRoundSchema, {
      file: file("findings", "1", "Review round 1"),
      round: 1,
      reviewer: "local",
      verdict: "findings",
      findings: [
        create(CardFindingSchema, { id: "1.1", title: "The flag is read twice", severity: "major", verdict: "fix", settled: "fix", reason: "one parse, passed down" }),
        create(CardFindingSchema, { id: "1.2", title: "A vague test name", settled: "open" }),
      ],
    }),
    create(FindingsRoundSchema, {
      file: file("findings", "FT-2.1/1", "Review round 1", { archived: true, series: "FT-2.1" }),
      round: 1,
    }),
  ],
  after: ref("FT-1", "Load the board at once"),
  blockedBy: [ref("FT-1", "Load the board at once"), ref("FT-9", "An older task")],
});

// a task's page also asks the tracker and the Day, which most cases have nothing to say about
beforeEach(() => {
  vi.spyOn(api.tasks, "getTask").mockResolvedValue({} as never);
  vi.spyOn(api.now, "getNow").mockResolvedValue({} as never);
  vi.spyOn(api.asks, "listAsks").mockResolvedValue({ open: [], answered: [] } as never);
});

afterEach(() => {
  openAsks.value = null;
  drafts.value = new Map();
  projects.value = [];
  projectsRead.value = "loading";
  vi.restoreAllMocks();
  document.body.innerHTML = "";
  forgetToken();
  homeOrder.value = { project: "", ids: [] };
  setProject("");
  history.replaceState(null, "", "/");
  runs.value = null;
});

describe("Home", () => {
  it("lists the user's own rows first, then the others'", () => {
    const { mine, others } = split(board.rows, "");
    expect(mine.map((e) => e.lead.key)).toEqual(["FT-2", "FT-3"]);
    expect(others.map((e) => e.lead.key)).toEqual(["FT-1", "FT-4"]);

    const root = mount(<HomeList board={board} project={P} query="" found={[]} />);
    const heads = [...root.querySelectorAll("h2")].map((h) => h.textContent);
    expect(heads).toEqual(["Yours", "Everyone else's"]);
    const ids = drawn(root);
    expect(ids).toEqual(["FT-2", "FT-3", "FT-1", "FT-4"]);
    // every row opens its card
    expect(root.querySelector(".f-row a")!.getAttribute("href")).toBe("/widgets/tasks/FT-2");
  });

  it("puts open work first and folds the finished at the end, the user's first in it", () => {
    const shipped = create(BoardSchema, {
      rows: [
        row("FT-9", "Shipped by me", { mine: true, stage: "done", person: "ana", pr: 40 }),
        row("FT-1", "Open and nobody's"),
        row("FT-8", "Shipped by ben", { stage: "done", person: "ben", pr: 41 }),
        row("FT-7", "Shipped by me too", { mine: true, stage: "done", person: "ana", pr: 42 }),
      ],
    });
    const root = mount(<HomeList board={shipped} project={P} query="" found={[]} />);
    const ids = drawn(root);
    expect(ids).toEqual(["FT-1", "FT-9", "FT-7", "FT-8"]);
    expect(root.textContent).toContain("Nothing of yours is open.");

    const fold = root.querySelector("details") as HTMLDetailsElement;
    expect(fold.open).toBe(false);
    expect(fold.querySelector("summary")!.textContent).toBe("3 finished");
    expect(fold.querySelectorAll(".f-row").length).toBe(3);
    // the first row outside the fold is an open one
    expect(root.querySelector(".f-row")!.closest("details")).toBeNull();
    expect(orderOf(shipped.rows)).toEqual(["FT-1", "FT-9", "FT-7", "FT-8"]);

    // a search shows its finished matches without a click
    const searched = mount(<HomeList board={shipped} project={P} query="ben" found={[]} />);
    expect((searched.querySelector("details") as HTMLDetailsElement).open).toBe(true);
  });

  it("draws a request once, naming every task it carries", () => {
    const bundle = (id: string, title: string) => {
      const r = row(id, title, { mine: id === "FT-12", stage: "done", pr: 91 });
      r.where!.pr!.head = "FT-11+FT-10+FT-12+FT-13/rank-findings";
      return r;
    };
    const b = create(BoardSchema, {
      rows: [bundle("FT-10", "Ten"), bundle("FT-11", "Eleven"), row("FT-2", "Open", { pr: 34 }), bundle("FT-12", "Twelve"), bundle("FT-13", "Thirteen")],
    });
    const list = entries(b.rows);
    expect(list.map((e) => [e.lead.key, ...e.riders.map((r) => r.key)])).toEqual([["FT-11", "FT-10", "FT-12", "FT-13"], ["FT-2"]]);
    // it is the user's when any of its rows is
    expect(list[0].mine).toBe(true);

    const root = mount(<HomeList board={b} project={P} query="" found={[]} />);
    expect(root.querySelectorAll(".f-row").length).toBe(2);
    const done = root.querySelector("details .f-row")!;
    expect([...done.querySelectorAll(".f-id")].map((e) => e.textContent)).toEqual(["FT-11", "FT-10", "FT-12", "FT-13"]);
    expect(done.querySelector(".m")!.textContent).toContain("Ships with FT-10 Ten, FT-12 Twelve");
    const numbers = [...root.querySelectorAll('[data-ref="pr"] .w')].map((e) => e.textContent);
    expect(new Set(numbers).size).toBe(numbers.length);

    // a search for one member keeps the whole line
    expect(split(b.rows, "thirteen").finished.length).toBe(1);
  });

  it("joins a task whose own request merged into a bundle's branch to that bundle's line", () => {
    const lead = row("FT-20", "The lead", { pr: 95 });
    lead.bundle = create(BundleSchema, {});
    const rider = row("FT-21", "Built in the branch", { pr: 95 });
    rider.in = "FT-20";
    // its row holds its own request, merged into the branch, and not the bundle's
    const absorbed = row("FT-22", "Merged into the branch", { pr: 61 });
    absorbed.in = "ft-20";
    // the same request and no bundle: a rider its merge left open is a line of its own
    const alone = row("FT-23", "Shipped alone", { pr: 96 });

    const list = entries([absorbed, alone, rider, lead]);
    expect(list.map((e) => [e.lead.key, ...e.riders.map((r) => r.key)])).toEqual([["FT-20", "FT-22", "FT-21"], ["FT-23"]]);
  });

  it("names a finished row by its task and opens its card, with a title or with none", () => {
    const bare = create(RowSchema, {
      key: "FT-5",
      stage: "done",
      where: create(WhereSchema, { pr: create(PrRefSchema, { number: 50, title: "FT-5: The request", url: "https://example.com/pull/50" }) }),
    });
    const request = create(RowSchema, {
      key: "#51",
      stage: "done",
      where: create(WhereSchema, { pr: create(PrRefSchema, { number: 51, title: "No task", url: "https://example.com/pull/51" }) }),
    });
    const b = create(BoardSchema, { rows: [row("FT-6", "Named by the ledger", { stage: "done", pr: 52 }), bare, request] });
    const cards = [...mount(<HomeList board={b} project={P} query="" found={[]} />).querySelectorAll(".f-row")];

    expect(cards[0].querySelector("a")!.getAttribute("href")).toBe("/widgets/tasks/FT-6");
    expect(cards[0].querySelector(".t")!.textContent).toBe("Named by the ledger");
    expect(cards[1].querySelector("a")!.getAttribute("href")).toBe("/widgets/tasks/FT-5");
    // a request no task names is still its request
    expect(cards[2].querySelector(".t")!.textContent).toBe("No task");
    expect(cards[2].querySelector("a")!.getAttribute("href")).toBe("https://example.com/pull/51");
  });

  it("filters by title, id, stage and person", () => {
    expect(board.rows.filter((r) => matches(r, "REPAIRS")).map((r) => r.key)).toEqual(["FT-2"]);
    expect(board.rows.filter((r) => matches(r, "review ft-2")).map((r) => r.key)).toEqual(["FT-2"]);
    expect(board.rows.filter((r) => matches(r, "ft-4")).map((r) => r.key)).toEqual(["FT-4"]);
    expect(board.rows.filter((r) => matches(r, "in review")).map((r) => r.key)).toEqual(["FT-2"]);
    expect(board.rows.filter((r) => matches(r, "ben")).map((r) => r.key)).toEqual(["FT-1", "FT-4"]);

    const root = mount(<HomeList board={board} project={P} query="picker" found={[]} />);
    expect(root.querySelectorAll(".f-row").length).toBe(1);
    expect(root.textContent).toContain("None of yours match.");
  });

  it("draws each list by whose move it is, and follows that order to the next task", () => {
    const by = (r: ReturnType<typeof row>, o: Parameters<typeof create<typeof ProgressSchema>>[1]) => {
      r.progress = create(ProgressSchema, { step: "reviewed", ...o });
      return r;
    };
    const many = Array.from({ length: OTHERS_SHOWN }, (_, i) => by(row(`FT-${100 + i}`, `Other ${i}`), { mover: "agent" }));
    const b = create(BoardSchema, {
      rows: [
        by(row("FT-1", "With an agent", { mine: true }), { mover: "agent" }),
        by(row("FT-2", "Waits for the checks", { mine: true }), { mover: "blocked" }),
        by(row("FT-3", "Mine to merge", { mine: true }), { mover: "person", viewer: true }),
        ...many,
        // the board lists it past the twelfth, and it waits for the reader
        by(row("FT-9", "Approve a teammate's"), { mover: "person", viewer: true }),
        row("FT-8", "Shipped", { stage: "done" }),
      ],
    });
    const root = mount(<HomeList board={b} project={P} query="" found={[]} />);
    expect(orderOf(b.rows)).toEqual(drawn(root));
    expect(drawn(root).slice(0, 4)).toEqual(["FT-3", "FT-1", "FT-2", "FT-9"]);
    expect(root.querySelector('[data-task="FT-9"]')!.closest("details")).toBeNull();
    expect(root.querySelector('[data-task="FT-111"]')!.closest("details")).not.toBeNull();
  });

  it("draws one list when no row is marked as the user's", () => {
    const plain = create(BoardSchema, { rows: [row("FT-1", "Load the board at once"), row("FT-4", "Tidy the picker")] });
    const root = mount(<HomeList board={plain} project={P} query="" found={[]} />);
    expect(root.querySelector("h2")).toBeNull();
    expect(root.querySelectorAll(".f-row").length).toBe(2);
  });

  it("lists a finished task the board does not hold, and not one it does", () => {
    const found = [ref("FT-90", "Shipped last month"), ref("FT-2", "Three quick repairs")];
    const root = mount(<HomeList board={board} project={P} query="f" found={found} />);
    const heads = [...root.querySelectorAll("h2")].map((h) => h.textContent);
    expect(heads).toContain("Finished or not on the board");
    const off = [...root.querySelectorAll('[data-block="off"] li .f-task')].map((li) => li.textContent);
    expect(off).toEqual(["FT-90 Shipped last month"]);
    expect(root.querySelector('[data-block="off"] a')!.getAttribute("href")).toBe("/widgets/tasks/FT-90");
  });

  it("says so when nothing matches", () => {
    const root = mount(<HomeList board={board} project={P} query="zzz" found={[]} />);
    expect(root.textContent).toContain("Nothing matches");
  });
});

describe("the task card", () => {
  const page = async (card: TaskCard, status?: RunStatus) => {
    caller.value = create(CallerSchema, { local: true });
    vi.spyOn(api.runs, "getRunStatus").mockResolvedValue(create(GetRunStatusResponseSchema, { runs: status ? [status] : [] }));
    vi.spyOn(api.artifacts, "getTaskCard").mockResolvedValue({ card } as never);
    const root = mount(<TaskView root={P} task={card.task!.id} />);
    await tick();
    await tick();
    return root;
  };
  const texts = (root: Element, sel: string) => [...root.querySelectorAll(sel)].map((e) => e.textContent);

  it("draws every part a task has", async () => {
    const root = await page(fullCard);
    expect(texts(root, ".part > h2")).toEqual(["Last review", "Verdict", "Depends on", "Details", "Files", "Explains"]);
    expect(texts(root, "h1")).toEqual(["Three quick repairs"]);
    expect(root.querySelector(".f-facts")!.textContent).toContain("1 approved, 2 findings open");
    expect(root.querySelector('a[href="https://example.com/pull/30"]')).not.toBeNull();
    const files = [...root.querySelectorAll(".aside .f-rows a")].map((l) => l.textContent);
    expect(files).toEqual(["Debug brief", "Plan", "Verdict", "Review round 1", "Handoff", "Demo report", "Published demo", "Earlier plan", "Review round 1"]);
    expect(root.querySelector('.aside a[href$="/demo"]')).not.toBeNull();
    expect(root.querySelector('a[href="https://example.com/demo"]')).not.toBeNull();
    // the task it builds on is listed once, though it also blocks it
    expect(texts(root, ".main .f-rows .f-task .f-id")).toEqual(["FT-1", "FT-9"]);
  });

  it("takes the checks from the run's own read while a run holds the task", async () => {
    const saved = await page(fullCard);
    expect(saved.querySelector(".places a[data-ref=pr]")!.getAttribute("aria-label")).toContain("checks green");
    const shipment = create(ShipmentSchema, {
      task: "FT-2",
      pr: "https://example.com/pull/34",
      prState: "OPEN",
      checks: { state: "red", failed: [{ name: "lint", url: "https://ci/lint" }] },
    });
    const live = await page(fullCard, create(RunStatusSchema, { shipment }));
    expect(live.querySelector(".places a[data-ref=pr]")!.getAttribute("aria-label")).toBe("PR #34 on GitHub, open, checks red, opens in a new tab");
    expect(live.querySelector('a[href="https://ci/lint"]')).not.toBeNull();
    expect(live.textContent).toContain("1 approved");
  });

  it("draws no section for a part that does not exist", async () => {
    const root = await page(create(TaskCardSchema, { task: ref("FT-5", "Nothing yet") }));
    expect(texts(root, ".part > h2")).toEqual(["Details", "Explains"]);
    expect(root.querySelector(".f-road")).toBeNull();
    expect(root.querySelector(".f-move")).toBeNull();

    const one = await page(create(TaskCardSchema, { task: ref("FT-5"), files: [{ file: file("plan", "FT-5", "Plan"), name: "Plan" }] }));
    expect(texts(one, ".part > h2")).toEqual(["Details", "Files", "Explains"]);
    expect(one.querySelector(".aside a")!.getAttribute("href")).toBe(`/widgets/tasks/FT-5/files/plan/FT-5`);
  });

  it("lists and opens a kind of file it has never heard of", async () => {
    const root = await page(create(TaskCardSchema, { task: ref("FT-5"), files: [{ file: file("sketch", "FT-5", "Sketch"), name: "Sketch", note: "Rough" }] }));
    const row = root.querySelector(".aside .f-rows li")!;
    expect(row.textContent).toBe("SketchRough");
    expect(row.querySelector("a")!.getAttribute("href")).toBe("/widgets/tasks/FT-5/files/sketch/FT-5");

    const read = vi.spyOn(api.artifacts, "getArtifact").mockResolvedValue({
      content: new TextEncoder().encode("a sketch"),
      artifact: create(ArtifactSchema, { kindName: "sketch", name: "FT-5", title: "Sketch", contentType: "text/markdown" }),
    } as never);
    const opened = mount(<ArtifactView root={P} task="FT-5" kind="sketch" name="FT-5" />);
    await tick();
    await tick();
    expect(read).toHaveBeenCalledWith({ project: P, task: "FT-5", kindName: "sketch", name: "FT-5" });
    expect(opened.textContent).toContain("a sketch");
  });

  it("links the task's servers that are up, and dates only the step the tracker dates", async () => {
    vi.spyOn(api.tasks, "getTask").mockResolvedValue({
      task: {
        ref: ref("FT-5", "Sort the list"),
        state: "OPEN",
        created: timestampFromDate(new Date("2025-12-18T00:00:00Z")),
        labels: ["ui"],
        properties: [
          { name: "Size", value: "Large" },
          { name: "PR", value: "https://github.com/acme/widgets/pull/12/files" },
          { name: "Page", value: "https://example.com/FT-5" },
          { name: "Spec", value: "see https://github.com/acme/widgets/issues/9" },
          { name: "Sprint", value: "" },
        ],
        text: "What it asks for.",
      },
    } as never);
    const run = (state: ServiceState, port: number, task = true) =>
      create(ServiceRunSchema, { service: `s${port}`, state, port, url: `http://localhost:${port}`, task: task ? ref("FT-5") : undefined, declared: true });
    const root = await page(
      create(TaskCardSchema, {
        task: { ...ref("FT-5", "Sort the list"), url: "https://example.com/FT-5" },
        pr: { number: 12, url: "https://github.com/acme/widgets/pull/12", state: "open" },
        progress: create(ProgressSchema, { step: "built", mover: "agent", move: "at implement" }),
        services: [run(ServiceState.READY, 3221), run(ServiceState.EXITED, 3222), run(ServiceState.READY, 3223, false)],
      }),
    );
    expect(texts(root, ".places a[href^='http://localhost']")).toEqual(["localhost:3221"]);
    expect(texts(root, ".f-road li small")).toEqual(["18 Dec 2025", "Now"]);
    // the tracker's fields stand under its name, without what the header says
    const part = [...root.querySelectorAll(".part")].find((p) => p.querySelector("h2")!.textContent === "In example.com")!;
    expect(texts(part, "dt")).toEqual(["Status", "Labels", "Size", "Spec"]);
    expect(texts(part, "dd").map((t) => t!.replaceAll("\u2060", ""))).toEqual(["Open", "ui", "Large", "see Issue #9, opens in a new tab"]);
    // the text starts open while there is no plan, without the lines the header says
    expect((root.querySelector(".f-fold:has(.f-doc)") as HTMLDetailsElement).open).toBe(true);
    expect(root.querySelector(".f-doc")!.textContent!.trim()).toBe("What it asks for.");
  });

  it("asks the tracker once through live events, again after the step moves, and says when it did not answer", async () => {
    const read = vi.spyOn(api.tasks, "getTask").mockRejectedValue(new Error("HTTP 502"));
    // the pages earlier tests left mounted read too
    const asked = () => read.mock.calls.filter(([r]) => r.id === "FT-51").length;
    const card = (step: string) => create(TaskCardSchema, { task: ref("FT-51", "Sort"), progress: create(ProgressSchema, { step }) });
    const root = await page(card("built"));
    for (let i = 0; i < 10; i++) {
      runs.value = [];
      await tick();
    }
    expect(asked()).toBe(1);
    expect(root.textContent).toContain("The task's text was not read: HTTP 502");
    expect(texts(root, "h1")).toEqual(["Sort"]);

    vi.spyOn(api.artifacts, "getTaskCard").mockResolvedValue({ card: card("reviewed") } as never);
    runs.value = [];
    for (let i = 0; i < 6; i++) await tick();
    expect(asked()).toBe(2);
  });

  it("gives the task's place in Now", async () => {
    vi.spyOn(api.now, "getNow").mockResolvedValue({
      now: nowOf({ tasks: ["FT-1", "FT-5", "FT-9"].map((id, i) => create(DayTaskSchema, { task: ref(id), state: i ? DayTaskState.PLANNED : DayTaskState.FINISHED, note: "after the deploy", additions: 891, deletions: 53 })) }),
    } as never);
    const root = await page(create(TaskCardSchema, { task: ref("FT-5", "Sort") }));
    const facts = root.querySelector(".f-facts")!.textContent!;
    expect(facts).toContain("1 of 2");
    expect(facts).toContain("after the deploy");
    expect(facts).toContain("+891");
  });

  it("answers an agent's question, sends nothing over it, and keeps the answer through a new read", async () => {
    const card = create(TaskCardSchema, {
      task: ref("FT-52", "Sort"),
      pr: create(PrRefSchema, { number: 34, url: "https://example.com/pull/34", state: "open" }),
      progress: create(ProgressSchema, { step: "reviewed", mover: "person", who: "ana", move: "pick one", about: { what: "pick one", kind: "answer" } }),
      actions: [create(CardActionSchema, { kind: CardActionKind.SETTLE, command: "/f10:resolve FT-52" })],
    });
    const run = create(RunStatusSchema, { run: create(RunSchema, { task: "FT-52", skill: "ship", ask: "1. Which one?" }) });
    projectsRead.value = "ok";
    setProject(P);
    openAsks.value = [
      create(AskSchema, { id: "a", labels: { task: "ft-52", main: "/code/widgets" }, questions: [{ n: 1, text: "Which one?", options: [] }] }),
      // the same id in another listed project
      create(AskSchema, { id: "b", labels: { task: "FT-52", main: "/code/gadgets" }, questions: [{ n: 1, text: "Not this", options: [] }] }),
      // and in a checkout no listed project's name matches
      create(AskSchema, { id: "c", labels: { task: "FT-52", main: "/c/odd-name" }, questions: [{ n: 1, text: "Mine too", options: [] }] }),
    ];
    const root = await page(card, run);
    expect(root.querySelectorAll("form.f-ask").length).toBe(2);
    expect(root.textContent).not.toContain("Not this");
    expect(root.querySelector(".tab")!.textContent).toBe("Your answer is needed");
    expect(root.textContent).not.toContain("Let agent fix it");
    // a note half typed when the question came stays, and cannot be sent as its answer
    const forward = vi.spyOn(api.runs, "forward");
    const note = root.querySelector<HTMLTextAreaElement>(".f-send textarea")!;
    note.value = "half a note";
    note.dispatchEvent(new Event("input", { bubbles: true }));
    await tick();
    root.querySelector<HTMLFormElement>(".f-send")!.requestSubmit();
    expect(root.querySelector<HTMLButtonElement>(".f-send button")!.disabled).toBe(true);
    expect(root.querySelector(".f-send")!.textContent).toContain("waits for your answer");
    expect(forward).not.toHaveBeenCalled();

    const box = root.querySelector<HTMLTextAreaElement>("form.f-ask textarea")!;
    box.value = "the first";
    box.dispatchEvent(new Event("input", { bubbles: true }));
    runs.value = [];
    await tick();
    await tick();
    expect(root.querySelector<HTMLTextAreaElement>("form.f-ask textarea")!.value).toBe("the first");

    // with no form to draw, the way to the answer stays
    openAsks.value = [];
    await tick();
    expect(root.querySelector(".f-move a.primary")!.getAttribute("href")).toBe(`/widgets/inbox`);
    expect(root.textContent).toContain("1. Which one?");
    expect(root.querySelector<HTMLTextAreaElement>(".f-send textarea")!.value).toBe("half a note");
  });

  it("sends its agent a message, and keeps one that was refused", async () => {
    const forward = vi.spyOn(api.runs, "forward").mockRejectedValueOnce(new Error("the agent is busy")).mockResolvedValue({ note: "" } as never);
    const root = await page(create(TaskCardSchema, { task: ref("FT-53", "Sort") }), create(RunStatusSchema, { run: create(RunSchema, { task: "FT-53" }) }));
    const box = root.querySelector<HTMLTextAreaElement>(".f-send textarea")!;
    const send = root.querySelector<HTMLFormElement>(".f-send")!;
    box.value = " look again ";
    box.dispatchEvent(new Event("input", { bubbles: true }));
    await tick();
    send.requestSubmit();
    await tick();
    await tick();
    expect(root.querySelector(".f-send [role=alert]")!.textContent).toContain("the agent is busy");
    expect(box.value).toBe(" look again ");
    send.requestSubmit();
    await tick();
    await tick();
    expect(forward).toHaveBeenLastCalledWith({ project: P, task: "FT-53", text: "look again" });
    expect(box.value).toBe("");
  });
});

describe("a task's page", () => {
  const local = () => (caller.value = create(CallerSchema, { local: true }));
  const cardOf = (id: string, title: string, start = false) =>
    vi.spyOn(api.artifacts, "getTaskCard").mockResolvedValue({
      card: create(TaskCardSchema, {
        task: ref(id, title),
        stage: "ready",
        actions: start ? [create(CardActionSchema, { kind: CardActionKind.START })] : [],
      }),
    } as never);
  const subtasks = create(GetRunStatusResponseSchema, {
    // a reply about another task is never drawn as this task's run
    runs: [
      create(RunStatusSchema, {
        shipment: create(ShipmentSchema, { task: "FT-8", title: "The first subtask", pr: "https://example.com/pull/22" }),
        gates: [create(GateSchema, { step: "implement", state: "done" })],
      }),
    ],
    subtasks: [
      create(SubtaskSchema, { id: "FT-8", title: "The first subtask", stage: "shipped", pr: "https://example.com/pull/22", prState: "merged" }),
      create(SubtaskSchema, { id: "FT-9", title: "The second subtask", stage: "building", step: "implement" }),
    ],
  });

  it("shows the card of a task that was never started, with no error", async () => {
    local();
    vi.spyOn(api.runs, "getRunStatus").mockRejectedValue(
      new ConnectError("FT-7 has no branch here: no run to read", Code.NotFound),
    );
    cardOf("FT-7", "Sort the list by date", true);

    const root = mount(<TaskView root={P} task="FT-7" />);
    await tick();
    await tick();

    expect(root.querySelector("h1")!.textContent).toBe("Sort the list by date");
    expect(root.querySelector('a[href="https://example.com/FT-7"]')).not.toBeNull();
    expect([...root.querySelectorAll("button")].some((b) => b.textContent === "Start")).toBe(true);
    expect(root.querySelector("[role=alert]")).toBeNull();
    expect(root.textContent).not.toContain("no run to read");
  });

  it("draws the card while the run status is still being read", async () => {
    local();
    vi.spyOn(api.runs, "getRunStatus").mockReturnValue(new Promise(() => {}) as never);
    cardOf("FT-7", "Sort the list by date", true);

    const root = mount(<TaskView root={P} task="FT-7" />);
    await tick();
    await tick();

    expect(root.querySelector("h1")!.textContent).toBe("Sort the list by date");
    expect(root.querySelector('a[href="https://example.com/FT-7"]')).not.toBeNull();
    expect(root.textContent).toContain("Reading its run");
  });

  it("opens a lead to its members with their sign-offs, and links a member to its bundle", async () => {
    local();
    vi.spyOn(api.runs, "getRunStatus").mockReturnValue(new Promise(() => {}) as never);
    const signOff = vi.spyOn(api.bundle, "signOff").mockResolvedValue({} as never);
    const cards = vi.spyOn(api.artifacts, "getTaskCard").mockImplementation((async (req: { task: string }) => ({
      card:
        req.task === "FT-7"
          ? create(TaskCardSchema, {
              task: ref("FT-7", "The lead"),
              bundle: create(BundleSchema, {
                members: [
                  create(BundleMemberSchema, { task: ref("FT-7", "The lead") }),
                  create(BundleMemberSchema, { task: ref("FT-8", "A member"), signOff: create(SignOffSchema, { who: "Ann" }) }),
                ],
              }),
            })
          : create(TaskCardSchema, { task: ref("FT-8", "A member"), inBundle: ref("FT-7", "The lead"), signOff: create(SignOffSchema, { who: "Ann" }) }),
    })) as never);

    const lead = mount(<TaskView root={P} task="FT-7" />);
    await tick();
    await tick();
    expect(lead.querySelector(".f-bundle summary")!.textContent).toBe("2 tasks ship together: 1 waiting");
    expect((lead.querySelector(".f-bundle details") as HTMLDetailsElement).open).toBe(true);
    expect([...lead.querySelectorAll(".f-bundle .f-row")].map((m) => m.getAttribute("data-member"))).toEqual(["FT-7", "FT-8"]);

    const reads = cards.mock.calls.length;
    (lead.querySelector('button[aria-label="Ann said OK: FT-8"]') as HTMLButtonElement).click();
    await tick();
    await tick();
    expect(signOff.mock.calls.map((c) => c[0])).toEqual([{ project: P, task: "FT-8", change: { case: "given", value: true } }]);
    // the card is read again, so the tick shows
    expect(cards.mock.calls.length).toBeGreaterThan(reads);

    const member = mount(<TaskView root={P} task="FT-8" />);
    await tick();
    await tick();
    expect(member.querySelector(".f-bundle")).toBeNull();
    expect(member.textContent).toContain("Ships with");
    expect(member.querySelector(`a[href="/widgets/tasks/FT-7"]`)).not.toBeNull();
    expect(member.querySelector(".f-signoff .f-tag")!.textContent).toBe("Waiting for Ann's OK");
  });

  it("keeps the card when the run status fails, with the error where the run would be", async () => {
    local();
    vi.spyOn(api.runs, "getRunStatus").mockRejectedValue(new ConnectError("the tracker did not answer", Code.Unavailable));
    cardOf("FT-7", "Sort the list by date", true);

    const root = mount(<TaskView root={P} task="FT-7" />);
    await tick();
    await tick();

    expect(root.querySelector("h1")!.textContent).toBe("Sort the list by date");
    expect([...root.querySelectorAll("button")].some((b) => b.textContent === "Start")).toBe(true);
    expect(root.querySelector("[role=alert]")!.textContent).toContain("the tracker did not answer");
  });

  it("keeps the run on the page when a later read of it fails, and says what the daemon warned", async () => {
    local();
    const running = create(GetRunStatusResponseSchema, {
      runs: [
        create(RunStatusSchema, {
          run: create(RunSchema, { task: "FT-70", skill: "ship", leaf: "implement" }),
          gates: [create(GateSchema, { step: "implement", state: "running" })],
        }),
      ],
    });
    const failed = new ConnectError("FT-70 has no branch here: no run to read", Code.Unknown, undefined, [
      { desc: PrintedSchema, value: { stderr: "warning: reading the subtasks: HTTP 502\n" } },
    ]);
    let asked = 0;
    vi.spyOn(api.runs, "getRunStatus").mockImplementation(((req: { task?: string }) => {
      if (req.task !== "FT-70") return Promise.resolve(create(GetRunStatusResponseSchema, {}));
      return ++asked === 1 ? Promise.resolve(running) : Promise.reject(failed);
    }) as never);
    cardOf("FT-70", "Sort the list by date");

    const root = mount(<TaskView root={P} task="FT-70" />);
    await tick();
    await tick();
    expect(root.querySelector(".f-gates")).not.toBeNull();

    runs.value = [];
    await tick();
    await tick();

    expect(asked).toBe(2);
    expect(root.querySelector(".f-gates")).not.toBeNull();
    expect(root.querySelector("[role=alert]")!.textContent).toBe(
      "Its run was not read: FT-70 has no branch here: no run to read · warning: reading the subtasks: HTTP 502",
    );
  });

  it("keeps the run when the card fails", async () => {
    local();
    vi.spyOn(api.runs, "getRunStatus").mockResolvedValue(
      create(GetRunStatusResponseSchema, {
        runs: [
          create(RunStatusSchema, {
            run: create(RunSchema, { task: "ft-7", skill: "ship", leaf: "implement" }),
            gates: [create(GateSchema, { step: "implement", state: "running" })],
          }),
        ],
      }),
    );
    vi.spyOn(api.artifacts, "getTaskCard").mockRejectedValue(new Error("the card was not read"));

    const root = mount(<TaskView root={P} task="FT-7" />);
    await tick();
    await tick();

    expect(root.querySelector("[role=alert]")!.textContent).toContain("the card was not read");
    expect(root.querySelector(".f-gates")).not.toBeNull();
  });

  it("lists a parent's subtasks and shows no subtask's pull request or flow as its own", async () => {
    local();
    vi.spyOn(api.runs, "getRunStatus").mockResolvedValue(subtasks);
    cardOf("FT-6", "A parent of two");

    const root = mount(<TaskView root={P} task="FT-6" />);
    await tick();
    await tick();

    expect(root.querySelector("h1")!.textContent).toBe("A parent of two");
    expect(root.querySelector(".f-gates")).toBeNull();
    expect(root.querySelector(".places a[data-ref=pr]")).toBeNull();

    const items = [...root.querySelectorAll(".main .f-row")];
    expect(items.map((li) => li.querySelector(".t")!.textContent)).toEqual(["The first subtask", "The second subtask"]);
    expect(items[0].querySelector("a[data-ref=task]")!.getAttribute("href")).toBe("/widgets/tasks/FT-8");
    expect(items[0].textContent).toContain("Shipped");
    expect(items[0].querySelector('a[href="https://example.com/pull/22"]')).not.toBeNull();
    expect(items[1].textContent).toContain("Building, implement");
    // the subtask's request is on its own line only
    expect(root.querySelectorAll('a[href="https://example.com/pull/22"]').length).toBe(1);
  });

  it("draws a subtask's bar, whose move it is and its checks", async () => {
    local();
    vi.spyOn(api.runs, "getRunStatus").mockResolvedValue(
      create(GetRunStatusResponseSchema, {
        subtasks: [
          create(SubtaskSchema, { id: "FT-8", title: "One", stage: "reviewing", step: "review:local", pr: "https://example.com/pull/22", prState: "open", checks: "red", progress: { step: "reviewed", mover: "agent", move: "at review:local" } }),
          create(SubtaskSchema, { id: "FT-9", title: "Two", stage: "not started", step: "after FT-8", progress: { step: "idea" } }),
          create(SubtaskSchema, { id: "FT-10", title: "Three", stage: "done", step: "finish", progress: { step: "done" } }),
        ],
      }),
    );
    cardOf("FT-6", "A parent of three");
    const root = mount(<TaskView root={P} task="FT-6" />);
    await tick();
    await tick();
    const items = [...root.querySelectorAll(".main .f-row")];
    expect(items.map((li) => li.querySelector(".f-stepbox")!.getAttribute("aria-label"))).toEqual([
      "Reviewed, step 4 of 6, an agent's move", "Idea, step 1 of 6", "Done, step 6 of 6",
    ]);
    expect(items[0].textContent).toContain("Agent: at review:local");
    expect(items[0].textContent).not.toContain("Reviewing");
    expect(items[0].querySelector("a[data-ref=pr]")!.getAttribute("aria-label")).toContain("checks red");
    expect(items[1].textContent).toContain("Not started, after FT-8");
    expect(items[2].textContent).not.toContain("finish");
  });

  it("says the priority and the tracker's status from the card, then as the tracker has them", async () => {
    local();
    let answer!: (v: unknown) => void;
    vi.spyOn(api.tasks, "getTask").mockReturnValue(new Promise((r) => (answer = r)) as never);
    vi.spyOn(api.runs, "getRunStatus").mockResolvedValue({ runs: [], subtasks: [] } as never);
    vi.spyOn(api.artifacts, "getTaskCard").mockResolvedValue({
      card: create(TaskCardSchema, { task: { id: "FT-7", title: "Sort" }, priority: "low", status: "Backlog" }),
    } as never);
    const root = mount(<TaskView root={P} task="FT-7" />);
    await tick();
    await tick();
    const facts = () => {
      const part = [...root.querySelectorAll(".part")].find((p) => p.querySelector("h2")!.textContent!.startsWith("In "))!;
      return [...part.querySelectorAll("dt")].map((dt) => `${dt.textContent}: ${dt.nextElementSibling!.textContent}`);
    };
    expect(facts()).toEqual(["Status: Backlog", "Priority: Low"]);
    answer({ task: create(TaskSchema, { ref: { id: "FT-7" }, state: "OPEN", status: "In progress", priority: "high", properties: [{ name: "Priority", value: "High" }, { name: "Team", value: "Web" }] }) });
    await tick();
    await tick();
    expect(facts()).toEqual(["Status: In progress", "Priority: High", "Team: Web"]);
  });

  it("shows no priority once the tracker says there is none", async () => {
    local();
    vi.spyOn(api.tasks, "getTask").mockResolvedValue({ task: create(TaskSchema, { ref: { id: "FT-7" }, state: "OPEN" }) } as never);
    vi.spyOn(api.runs, "getRunStatus").mockResolvedValue({ runs: [], subtasks: [] } as never);
    vi.spyOn(api.artifacts, "getTaskCard").mockResolvedValue({ card: create(TaskCardSchema, { task: { id: "FT-7", title: "Sort" }, priority: "low", status: "Backlog" }) } as never);
    const root = mount(<TaskView root={P} task="FT-7" />);
    await tick();
    await tick();
    const part = [...root.querySelectorAll(".part")].find((p) => p.querySelector("h2")!.textContent!.startsWith("In "))!;
    expect(part.textContent).toContain("Open");
    expect(part.textContent).not.toContain("Priority");
  });

  it("keeps a slow run status through a live event, and reads once more after it", async () => {
    local();
    let answer!: (v: unknown) => void;
    let asked = 0;
    // the store, and the pages earlier tests left mounted, read through the same call
    vi.spyOn(api.runs, "getRunStatus").mockImplementation(((req: { task?: string }) => {
      if (req.task !== "FT-60") return Promise.resolve(create(GetRunStatusResponseSchema, {}));
      asked++;
      return asked === 1 ? new Promise((r) => (answer = r)) : Promise.resolve(subtasks);
    }) as never);
    cardOf("FT-60", "A parent of two");

    const root = mount(<TaskView root={P} task="FT-60" />);
    await tick();
    runs.value = [];
    await tick();
    runs.value = [];
    await tick();
    expect(asked).toBe(1);
    expect(root.querySelector(".main .f-row")).toBeNull();

    answer(subtasks);
    await tick();
    await tick();

    expect(root.querySelectorAll(".main .f-row").length).toBe(2);
    // the ticks during the read ask for one more, and nothing reads on after it
    const was = asked;
    expect(was).toBeGreaterThan(1);
    for (let i = 0; i < 5; i++) await tick();
    expect(asked).toBe(was);
  });
});

describe("no bare number", () => {
  it("is shown by any page while the title is known", async () => {
    caller.value = create(CallerSchema, { local: true });

    vi.spyOn(api.artifacts, "getTaskCard").mockResolvedValue({ card: fullCard } as never);
    const pages = [
      mount(<HomeList board={board} project={P} query="" found={[ref("FT-90", "Shipped last month")]} />),
      mount(<TaskView root={P} task="FT-2" />),
    ];
    await tick();
    await tick();
    for (const page of pages) {
      const text = bare(page);
      expect(text).not.toMatch(/\b[A-Z]+-\d+\b/);
      expect(text).not.toMatch(/#\d+/);
      // and every reference that is drawn has its name
      for (const r of page.querySelectorAll("[data-ref]")) {
        expect(r.querySelector(".ref-id, .f-id, .w"), r.textContent ?? "").not.toBeNull();
      }
    }
  });
});

describe("the demo page", () => {
  const demoCard = (id: string, title: string, withDemo: boolean) =>
    create(TaskCardSchema, {
      task: ref(id, title),
      demo: withDemo ? create(DemoSchema, { report: file("demo", "report.html", "Demo report") }) : undefined,
    });

  it("follows the home's order to the next task", () => {
    homeOrder.value = { project: P, ids: ["FT-2", "FT-3", "FT-1"] };
    expect(nextTask(P, "FT-2")).toBe("FT-3");
    expect(nextTask("/code/widgets.FT-2-x", "ft-3")).toBe("FT-1");
    expect(nextTask(P, "FT-1")).toBe("");
    expect(nextTask(P, "FT-99")).toBe("");
    expect(nextTask("/code/gadgets", "FT-2")).toBe("");

    expect(nextHref(P, demoCard("FT-3", "x", true), "FT-3")).toBe("/widgets/tasks/FT-3/demo");
    expect(nextHref(P, demoCard("FT-3", "x", false), "FT-3")).toBe("/widgets/tasks/FT-3");
    expect(nextHref(P, null, "FT-3")).toBe("/widgets/tasks/FT-3");
  });

  it("shows the report in a sandboxed frame, with the way back and on", async () => {
    homeOrder.value = { project: P, ids: ["FT-2", "FT-3"] };
    vi.spyOn(api.artifacts, "getTaskCard").mockImplementation((async (req: { task: string }) => ({
      card: req.task === "FT-2" ? demoCard("FT-2", "Three quick repairs", true) : demoCard("FT-3", "A home page per project", true),
    })) as never);
    vi.spyOn(api.artifacts, "getArtifact").mockResolvedValue({
      content: new TextEncoder().encode("<p>what it does</p><script>alert(1)</script>"),
      artifact: file("demo", "report.html", "Demo report"),
    } as never);

    const root = mount(<DemoView root={P} task="FT-2" />);
    await tick();
    await tick();
    await tick();

    const frame = root.querySelector("iframe")!;
    expect(frame.getAttribute("sandbox")).toBe("allow-popups allow-popups-to-escape-sandbox");
    expect(frame.getAttribute("srcdoc")).toContain("what it does");
    expect(frame.getAttribute("srcdoc")).not.toContain("<script");

    const back = root.querySelector("header a")!;
    expect(back.getAttribute("href")).toBe("/widgets/tasks/FT-2");
    expect(back.textContent).toBe("FT-2 Three quick repairs");
    const on = root.querySelector("nav a")!;
    expect(on.getAttribute("href")).toBe("/widgets/tasks/FT-3/demo");
    expect(on.textContent).toBe("Next: FT-3 A home page per project");
  });

  it("takes the order from the saved board after a reload", async () => {
    caller.value = create(CallerSchema, { local: true });
    const getBoard = vi.spyOn(api.board, "getBoard").mockResolvedValue({ board, saved: true } as never);
    vi.spyOn(api.artifacts, "getTaskCard").mockImplementation((async (req: { task: string }) => ({
      card: demoCard(req.task, req.task === "FT-2" ? "Three quick repairs" : "A home page per project", false),
    })) as never);

    const root = mount(<DemoView root={P} task="FT-2" />);
    await tick();
    await tick();
    await tick();

    expect(getBoard.mock.calls[0][0]).toMatchObject({ project: P, freshness: BoardFreshness.SAVED });
    expect(homeOrder.value.ids).toEqual(["FT-2", "FT-3", "FT-1", "FT-4"]);
    const links = [...root.querySelectorAll("nav a")];
    expect(links.map((l) => l.textContent)).toEqual(["Next: FT-3 A home page per project"]);
    expect(root.textContent).toContain("No demo report");
  });

  it("leaves the next link out with no order, and links a published-only report", async () => {
    vi.spyOn(api.artifacts, "getTaskCard").mockResolvedValue({
      card: create(TaskCardSchema, { task: ref("FT-2", "Three quick repairs"), demo: create(DemoSchema, { url: "https://example.com/demo" }) }),
    } as never);

    const root = mount(<DemoView root={P} task="FT-2" />);
    await tick();
    await tick();

    expect(root.querySelectorAll("nav a").length).toBe(1);
    expect(root.querySelector("iframe")).toBeNull();
    expect(root.querySelector('a[href="https://example.com/demo"]')!.textContent).toBe("Open the published demo report");
  });
});

describe("a file's page", () => {
  const markdown = (text: string) => ({ content: new TextEncoder().encode(text), artifact: { title: `Title of ${text}`, contentType: "text/markdown; charset=utf-8" } });

  it("clears one file before the next, forgets an old error, and learns its task's name", async () => {
    caller.value = create(CallerSchema, { local: true });
    vi.spyOn(api.artifacts, "getTaskCard").mockResolvedValue({ card: { task: ref("FT-81", "Named by its card") } } as never);
    const answers: Record<string, () => Promise<unknown>> = {
      "1": async () => markdown("first"),
      "2": () => new Promise(() => {}),
      "3": async () => Promise.reject(new Error("gone")),
    };
    vi.spyOn(api.artifacts, "getArtifact").mockImplementation(((r: { name: string }) => answers[r.name]()) as never);
    const root = document.createElement("div");
    document.body.append(root);
    const open = async (name: string) => {
      render(<ArtifactView root={P} task="FT-81" kind="verdict" name={name} />, root);
      await tick();
      await tick();
    };
    await open("1");
    expect(root.querySelector(".f-doc")!.textContent).toContain("first");
    expect(root.querySelector("h1")!.textContent).toBe("Title of first");
    expect(root.querySelector("header a")!.textContent).toBe("FT-81 Named by its card");
    await open("2");
    expect(root.querySelector(".f-doc")).toBeNull();
    expect(root.textContent).toContain("Loading");
    await open("3");
    expect(root.querySelector("[role=alert]")!.textContent).toContain("gone");
    await open("1");
    expect(root.querySelector("[role=alert]")).toBeNull();
    expect(root.querySelector(".f-doc")!.textContent).toContain("first");
  });
});

describe("signing in from f10 web", () => {
  it("takes the code out of the address", () => {
    history.replaceState(null, "", "/widgets/candidates?q=x#code=abc123");
    expect(takeCode()).toBe("abc123");
    expect(location.hash).toBe("");
    expect(location.pathname + location.search).toBe("/widgets/candidates?q=x");
    expect(takeCode()).toBe("");
  });

  it("tells f10's own machine by the address", () => {
    expect(loopback("127.0.0.1")).toBe(true);
    expect(loopback("localhost")).toBe(true);
    expect(loopback("mac.tail1234.ts.net")).toBe(false);
  });
});

describe("pages that write a task themselves", () => {
  it("head an ask's notification with the task's name", () => {
    expect(askTitle("FT-1", "Load the board at once")).toBe("Load the board at once (FT-1) asks");
    expect(askTitle("FT-1", "")).toBe("FT-1 asks");
    expect(askTitle(undefined, "")).toBe("An agent asks");
  });
});

describe("where an address leads", () => {
  it("opens Now at the root, else the first page the token can use", () => {
    caller.value = create(CallerSchema, { local: true });
    expect(landing()).toEqual({ page: "now" });
    caller.value = create(CallerSchema, { procedures: [P_LIST_ASKS] });
    expect(landing()).toEqual({ page: "inbox" });
  });
});
