import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { render } from "preact";
import { afterEach, describe, expect, it, vi } from "vitest";

import {
  ArtifactKind,
  ArtifactSchema,
  CardActionKind,
  CardActionSchema,
  CardFindingSchema,
  CardVerdictSchema,
  DemoSchema,
  FindingsRoundSchema,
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
import { PrintedSchema } from "../../../gen/f10/v1/caller_pb";
import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import {
  GateSchema,
  GetRunStatusResponseSchema,
  RunSchema,
  RunStatusSchema,
  ShipmentSchema,
  SubtaskSchema,
} from "../../../gen/f10/v1/runs_pb";
import { TaskRefSchema } from "../../../gen/f10/v1/tasks_pb";
import { P as procs } from "../api";
import { landing, placeOf, switchHref, tabOf } from "../shell/pages";
import { caller, forgetToken, loopback, takeCode } from "../session";
import { api, homeOrder, nextTask, rememberTitles, runs, setProject } from "../store";
import { askTitle } from "../notify";
import { PrLink, prNumber, TaskLink } from "./common";
import { Started, startReply } from "./Start";
import { DemoView, nextHref } from "./Demo";
import { entries, HomeList, matches, orderOf, OTHERS_SHOWN, split } from "./Home";
import { CardBody, seriesOf, settled, TaskView } from "./Task";

const P = "github.com/acme/widgets";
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

const file = (kind: ArtifactKind, name: string, title: string, o: { archived?: boolean; series?: string } = {}) =>
  create(ArtifactSchema, { kind, name, title, archived: o.archived ?? false, series: o.series ?? "", modified: timestampFromDate(new Date()) });

const fullCard = create(TaskCardSchema, {
  task: ref("FT-2", "Three quick repairs"),
  stage: "in review",
  pr: create(PrRefSchema, { number: 34, title: "Repair three things", url: "https://example.com/pull/34", state: "open", checks: "green" }),
  review: create(ReviewFactsSchema, { approvals: 1, open: 2 }),
  earlierPrs: [create(PrRefSchema, { number: 30, title: "The first try", url: "https://example.com/pull/30" })],
  demo: create(DemoSchema, { report: file(ArtifactKind.DEMO, "report.html", "Demo report"), url: "https://example.com/demo" }),
  plan: file(ArtifactKind.PLAN, "FT-2", "Plan"),
  earlierPlans: [file(ArtifactKind.PLAN, "FT-2.1", "Plan (archived)", { archived: true })],
  handoff: file(ArtifactKind.HANDOFF, "FT-2", "Handoff"),
  verdicts: [
    create(CardVerdictSchema, {
      file: file(ArtifactKind.VERDICT, "1", "plan FT-2"),
      judged: "plan",
      verdict: "proceed with changes",
      reason: "one change folds in",
      done: "folded into plan",
    }),
  ],
  rounds: [
    create(FindingsRoundSchema, {
      file: file(ArtifactKind.FINDINGS, "1", "Review round 1"),
      round: 1,
      reviewer: "local",
      verdict: "findings",
      findings: [
        create(CardFindingSchema, { id: "1.1", title: "The flag is read twice", severity: "major", verdict: "fix", reason: "one parse, passed down" }),
        create(CardFindingSchema, { id: "1.2", title: "A vague test name" }),
      ],
    }),
    create(FindingsRoundSchema, {
      file: file(ArtifactKind.FINDINGS, "FT-2.1/1", "Review round 1", { archived: true, series: "FT-2.1" }),
      round: 1,
    }),
  ],
  after: ref("FT-1", "Load the board at once"),
  blockedBy: [ref("FT-1", "Load the board at once"), ref("FT-9", "An older task")],
});

afterEach(() => {
  vi.restoreAllMocks();
  document.body.innerHTML = "";
  forgetToken();
  homeOrder.value = { project: "", ids: [] };
  setProject("");
  history.replaceState(null, "", "/");
  runs.value = null;
});

describe("TaskLink and PrLink", () => {
  it("draw the name first and the id or number second", () => {
    const t = mount(<TaskLink task={ref("FT-12", "Three quick repairs")} project={P} />);
    expect(t.textContent).toBe("Three quick repairsFT-12");
    expect(t.querySelector("a")!.getAttribute("href")).toBe(`/task?p=${encodeURIComponent(P)}&t=FT-12`);
    expect(t.querySelector(".ref-name")!.textContent).toBe("Three quick repairs");
    expect(t.querySelector(".ref-id")!.textContent).toBe("FT-12");

    const pr = mount(<PrLink pr={{ number: 34, title: "Repair three things", url: "https://example.com/pull/34" }} project={P} />);
    expect(pr.textContent).toBe("Repair three thingsPR #34");
    expect(pr.querySelector("a")!.target).toBe("_blank");
  });

  it("show the id alone only while no title is known, and take one a board brought", () => {
    let t = mount(<TaskLink task={{ id: "FT-77" }} project="/c/widgets.FT-77-x" />);
    expect(t.textContent).toBe("FT-77");

    rememberTitles(P, [{ id: "FT-77", title: "Known from the board" }], [{ number: 77, title: "Its request" }]);
    t = mount(<TaskLink task={{ id: "ft-77" }} project="/c/widgets.FT-77-x" />);
    expect(t.textContent).toBe("Known from the boardft-77");

    // a run carries its request's address alone
    expect(prNumber({ url: "https://github.com/acme/widgets/pull/77" })).toBe(77);
    expect(prNumber({ url: "https://gitlab.com/acme/widgets/-/merge_requests/8" })).toBe(8);
    const pr = mount(<PrLink pr={{ url: "https://github.com/acme/widgets/pull/77" }} project="/c/widgets" />);
    expect(pr.textContent).toBe("Its requestPR #77");

    // another project's title is not borrowed
    expect(mount(<TaskLink task={{ id: "FT-77" }} project="/c/gadgets" />).textContent).toBe("FT-77");
  });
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
    expect(root.querySelector(".f-row a")!.getAttribute("href")).toContain("/task?");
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

    expect(cards[0].querySelector("a")!.getAttribute("href")).toContain("/task?");
    expect(cards[0].querySelector(".t")!.textContent).toBe("Named by the ledger");
    expect(cards[1].querySelector("a")!.getAttribute("href")).toContain("t=FT-5");
    // a request no task names is still its request
    expect(cards[2].querySelector(".t")!.textContent).toBe("No task");
    expect(cards[2].querySelector("a")!.getAttribute("href")).toBe("https://example.com/pull/51");
  });

  it("filters by title, id, stage and person", () => {
    expect(board.rows.filter((r) => matches(r, "REPAIRS")).map((r) => r.key)).toEqual(["FT-2"]);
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
    expect(root.querySelector('[data-block="off"] a')!.getAttribute("href")).toContain("t=FT-90");
  });

  it("says so when nothing matches", () => {
    const root = mount(<HomeList board={board} project={P} query="zzz" found={[]} />);
    expect(root.textContent).toContain("Nothing matches");
  });
});

describe("the task card", () => {
  it("draws every part a task has", () => {
    const root = mount(<CardBody card={fullCard} project={P} />);
    const heads = [...root.querySelectorAll("h2")].map((h) => h.textContent);
    expect(heads).toEqual(["Pull request", "Demo", "Plan", "Verdicts", "Review findings", "Handoff", "Depends on"]);
    expect(root.textContent).toContain("1 approved · 2 findings open");
    expect(root.querySelector('a[href^="/demo?"]')).not.toBeNull();
    expect(root.querySelector('a[href="https://example.com/demo"]')).not.toBeNull();
    // the task it builds on is listed once, though it also blocks it
    const deps = [...root.querySelectorAll("section:last-child .ref-id")].map((e) => e.textContent);
    expect(deps).toEqual(["FT-1", "FT-9"]);
  });

  it("shows how each finding was settled", () => {
    const root = mount(<CardBody card={fullCard} project={P} />);
    const items = [...root.querySelectorAll(".findings li")].map((li) => li.textContent);
    expect(items[0]).toContain("fix");
    expect(items[0]).toContain("The flag is read twice");
    expect(items[0]).toContain("one parse, passed down");
    expect(items[1]).toContain("open");
    expect(settled(fullCard.rounds[0].findings[1])).toBe("open");
    // an earlier request's rounds fold below the open series
    expect(seriesOf(fullCard.rounds).map((s) => s.series)).toEqual(["", "FT-2.1"]);
    expect(root.querySelector("details summary")!.textContent).toContain("earlier pull request");
  });

  it("leaves the checks to the run's own read while a run holds the task", () => {
    const saved = mount(<CardBody card={fullCard} project={P} />);
    expect(saved.textContent).toContain("checks green");
    const live = mount(<CardBody card={fullCard} project={P} live />);
    expect(live.textContent).not.toContain("checks green");
    expect(live.textContent).toContain("1 approved");
  });

  it("draws no section for a part that does not exist", () => {
    const root = mount(<CardBody card={create(TaskCardSchema, { task: ref("FT-5", "Nothing yet") })} project={P} />);
    expect(root.querySelectorAll("section").length).toBe(0);
    expect(root.textContent).toBe("");

    const one = mount(
      <CardBody card={create(TaskCardSchema, { task: ref("FT-5"), plan: file(ArtifactKind.PLAN, "FT-5", "Plan") })} project={P} />,
    );
    expect([...one.querySelectorAll("h2")].map((h) => h.textContent)).toEqual(["Plan"]);
    expect(one.querySelector("a")!.getAttribute("href")).toBe(`/artifact?p=${encodeURIComponent(P)}&t=FT-5&k=plan&n=FT-5`);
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

    expect(root.querySelector("h2")!.textContent).toContain("Sort the list by date");
    expect(root.querySelector('a[href="https://example.com/FT-7"]')).not.toBeNull();
    expect([...root.querySelectorAll("button")].some((b) => b.textContent === "Start")).toBe(true);
    expect(root.querySelector(".error")).toBeNull();
    expect(root.textContent).not.toContain("no run to read");
  });

  it("draws the card while the run status is still being read", async () => {
    local();
    vi.spyOn(api.runs, "getRunStatus").mockReturnValue(new Promise(() => {}) as never);
    cardOf("FT-7", "Sort the list by date", true);

    const root = mount(<TaskView root={P} task="FT-7" />);
    await tick();
    await tick();

    expect(root.querySelector("h2")!.textContent).toContain("Sort the list by date");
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
    (lead.querySelector('button[aria-label="Mark accepted: FT-8, by Ann"]') as HTMLButtonElement).click();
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
    expect(member.querySelector(`a[href="/task?p=${encodeURIComponent(P)}&t=FT-7"]`)).not.toBeNull();
    expect(member.querySelector(".f-signoff .f-tag")!.textContent).toBe("Ann has to accept it");
  });

  it("keeps the card when the run status fails, with the error where the run would be", async () => {
    local();
    vi.spyOn(api.runs, "getRunStatus").mockRejectedValue(new ConnectError("the tracker did not answer", Code.Unavailable));
    cardOf("FT-7", "Sort the list by date", true);

    const root = mount(<TaskView root={P} task="FT-7" />);
    await tick();
    await tick();

    expect(root.querySelector("h2")!.textContent).toContain("Sort the list by date");
    expect([...root.querySelectorAll("button")].some((b) => b.textContent === "Start")).toBe(true);
    expect(root.querySelector(".error")!.textContent).toContain("the tracker did not answer");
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
    expect(root.querySelector(".gates")).not.toBeNull();

    runs.value = [];
    await tick();
    await tick();

    expect(asked).toBe(2);
    expect(root.querySelector(".gates")).not.toBeNull();
    expect(root.querySelector(".error")!.textContent).toBe(
      "FT-70 has no branch here: no run to read · warning: reading the subtasks: HTTP 502",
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

    expect(root.querySelector(".error")!.textContent).toContain("the card was not read");
    expect(root.querySelector(".gates")).not.toBeNull();
  });

  it("lists a parent's subtasks and shows no subtask's pull request or flow as its own", async () => {
    local();
    vi.spyOn(api.runs, "getRunStatus").mockResolvedValue(subtasks);
    cardOf("FT-6", "A parent of two");

    const root = mount(<TaskView root={P} task="FT-6" />);
    await tick();
    await tick();

    expect(root.querySelector("h2")!.textContent).toContain("A parent of two");
    expect(root.querySelector(".gates")).toBeNull();
    expect(root.querySelector(".checks")).toBeNull();

    const items = [...root.querySelectorAll(".subtasks li")];
    expect(items.map((li) => li.querySelector(".ref-name")!.textContent)).toEqual(["The first subtask", "The second subtask"]);
    expect(items[0].querySelector('a[href^="/task?"]')!.getAttribute("href")).toContain("t=FT-8");
    expect(items[0].textContent).toContain("shipped");
    expect(items[0].querySelector('a[href="https://example.com/pull/22"]')).not.toBeNull();
    expect(items[1].textContent).toContain("building · implement");
    // the subtask's request is on its own line only
    expect(root.querySelectorAll('a[href="https://example.com/pull/22"]').length).toBe(1);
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
    expect(root.querySelector(".subtasks")).toBeNull();

    answer(subtasks);
    await tick();
    await tick();

    expect(root.querySelectorAll(".subtasks li").length).toBe(2);
    // the ticks during the read ask for one more, and nothing reads on after it
    const was = asked;
    expect(was).toBeGreaterThan(1);
    for (let i = 0; i < 5; i++) await tick();
    expect(asked).toBe(was);
  });
});

describe("no bare number", () => {
  it("is shown by any page while the title is known", () => {
    rememberTitles(P, [], [{ number: 34, title: "Repair three things" }]);
    caller.value = create(CallerSchema, { local: true });

    const pages = [
      mount(<HomeList board={board} project={P} query="" found={[ref("FT-90", "Shipped last month")]} />),
      mount(<CardBody card={fullCard} project={P} />),
    ];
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
      demo: withDemo ? create(DemoSchema, { report: file(ArtifactKind.DEMO, "report.html", "Demo report") }) : undefined,
    });

  it("follows the home's order to the next task", () => {
    homeOrder.value = { project: P, ids: ["FT-2", "FT-3", "FT-1"] };
    expect(nextTask(P, "FT-2")).toBe("FT-3");
    expect(nextTask("/c/widgets.FT-2-x", "ft-3")).toBe("FT-1");
    expect(nextTask(P, "FT-1")).toBe("");
    expect(nextTask(P, "FT-99")).toBe("");
    expect(nextTask("github.com/acme/gadgets", "FT-2")).toBe("");

    expect(nextHref(P, demoCard("FT-3", "x", true), "FT-3")).toContain("/demo?");
    expect(nextHref(P, demoCard("FT-3", "x", false), "FT-3")).toContain("/task?");
    expect(nextHref(P, null, "FT-3")).toContain("/task?");
  });

  it("shows the report in a sandboxed frame, with the way back and on", async () => {
    homeOrder.value = { project: P, ids: ["FT-2", "FT-3"] };
    vi.spyOn(api.artifacts, "getTaskCard").mockImplementation((async (req: { task: string }) => ({
      card: req.task === "FT-2" ? demoCard("FT-2", "Three quick repairs", true) : demoCard("FT-3", "A home page per project", true),
    })) as never);
    vi.spyOn(api.artifacts, "getArtifact").mockResolvedValue({
      content: new TextEncoder().encode("<p>what it does</p><script>alert(1)</script>"),
      artifact: file(ArtifactKind.DEMO, "report.html", "Demo report"),
    } as never);

    const root = mount(<DemoView root={P} task="FT-2" />);
    await tick();
    await tick();
    await tick();

    const frame = root.querySelector("iframe")!;
    expect(frame.getAttribute("sandbox")).toBe("allow-popups allow-popups-to-escape-sandbox");
    expect(frame.getAttribute("srcdoc")).toContain("what it does");
    expect(frame.getAttribute("srcdoc")).not.toContain("<script");

    const links = [...root.querySelectorAll("nav a")];
    expect(links[0].getAttribute("href")).toContain("/task?");
    expect(links[0].textContent).toBe("Three quick repairsFT-2");
    expect(links[1].getAttribute("href")).toContain("/demo?");
    expect(links[1].textContent).toBe("Next: A home page per projectFT-3");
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
    expect(links.length).toBe(2);
    expect(links[1].textContent).toBe("Next: A home page per projectFT-3");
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

describe("signing in from f10 dashboard", () => {
  it("takes the code out of the address", () => {
    history.replaceState(null, "", "/project?p=x#code=abc123");
    expect(takeCode()).toBe("abc123");
    expect(location.hash).toBe("");
    expect(location.pathname + location.search).toBe("/project?p=x");
    expect(takeCode()).toBe("");
  });

  it("tells f10's own machine by the address", () => {
    expect(loopback("127.0.0.1")).toBe(true);
    expect(loopback("localhost")).toBe(true);
    expect(loopback("mac.tail1234.ts.net")).toBe(false);
  });
});

describe("pages that write a task themselves", () => {
  it("name a started task first, and leave a batch's ids as typed", () => {
    rememberTitles(P, [{ id: "FT-1", title: "Load the board at once" }]);
    const root = mount(<Started task="FT-1" branch="FT-1/load" project={P} />);
    expect(root.textContent).toBe("Started Load the board at onceFT-1 on FT-1/load");
    expect(bare(root)).not.toMatch(/\bFT-\d+\b(?!\/)/);
    expect(startReply({ batch: 0, attached: false, task: "FT-1", branch: "FT-1/load" }, "FT-1")).toBe("");
  });

  it("head an ask's notification with the task's name", () => {
    expect(askTitle("FT-1", "Load the board at once")).toBe("Load the board at once (FT-1) asks");
    expect(askTitle("FT-1", "")).toBe("FT-1 asks");
    expect(askTitle(undefined, "")).toBe("An agent asks");
  });
});

describe("where an address leads", () => {
  it("opens Today at the root, else the first page the token can use", () => {
    caller.value = create(CallerSchema, { local: true });
    expect(landing()).toBe("/day");
    caller.value = create(CallerSchema, { procedures: [P_LIST_ASKS] });
    expect(landing()).toBe("/inbox");
  });

  it("keeps every old address", () => {
    caller.value = create(CallerSchema, { local: true });
    for (const path of ["/", "/runs", "/me", "/nowhere"]) expect(placeOf(path)).toBe("/day");
    expect(placeOf("/project")).toBe("/candidates");
    for (const path of ["/candidates", "/day", "/inbox", "/task", "/pick", "/start"]) expect(placeOf(path)).toBe(path);
    // a task has no tab of its own
    expect(["/task", "/demo", "/artifact", "/project"].map(tabOf)).toEqual(["/day", "/day", "/day", "/candidates"]);
  });

  it("keeps the page over a switch, and goes to Today from a task, a file or a past day", () => {
    caller.value = create(CallerSchema, { local: true });
    for (const path of ["/day", "/inbox", "/agents", "/candidates", "/board", "/servers", "/start", "/capture"])
      expect(switchHref("b", path)).toBe(`${path}?p=b`);
    for (const path of ["/task", "/demo", "/artifact", "/pick", "/"]) expect(switchHref("b", path)).toBe("/day?p=b");
  });
});
