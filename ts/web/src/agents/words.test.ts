import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { describe, expect, it } from "vitest";

import { AgentSchema, AgentStatus, WorkspaceSchema } from "../../../gen/agents/v1/agents_pb";
import { AnswerSource, AskSchema, QuestionSchema } from "../../../gen/agents/v1/asks_pb";
import { GateSchema, PhaseStatus, RunSchema, RunStatusSchema } from "../../../gen/f10/v1/runs_pb";
import { type AgentRow, agentRows, groupsOf } from "./rows";
import { answeredWhere, choice, chosen, countLine, firstQuestion, flowOf, nowOf, said, titleOf } from "./words";

type RunInit = Partial<{
  task: string; root: string; at: number; plan: PhaseStatus; ship: PhaseStatus; capture: PhaseStatus;
  leaf: string; place: number; labels: string[]; note: string; wait: string; gates: object[]; title: string;
}>;

const run = (r: RunInit) =>
  create(RunStatusSchema, {
    run: create(RunSchema, {
      task: r.task ?? "FT-7",
      root: r.root ?? "/c/f10.FT-7-x",
      capture: r.capture ?? PhaseStatus.DONE,
      plan: r.plan ?? PhaseStatus.DONE,
      ship: r.ship ?? PhaseStatus.RUNNING,
      leaf: r.leaf ?? "",
      at: r.place ?? 0,
      labels: r.labels ?? [],
      note: r.note ?? "",
      wait: r.wait ?? "",
      updated: timestampFromDate(new Date(Date.UTC(2026, 11, 17, r.at ?? 0))),
    }),
    gates: (r.gates ?? []).map((g) => create(GateSchema, g)),
    shipment: r.title ? { task: r.task ?? "FT-7", title: r.title } : undefined,
  });

describe("agentRows", () => {
  const spaces = [
    create(WorkspaceSchema, { id: "w1", label: "f10", path: "/c/f10" }),
    create(WorkspaceSchema, { id: "w2", label: "FT-7", path: "/c/f10.FT-7-x" }),
    create(WorkspaceSchema, { id: "w3", label: "r3", path: "/c/r3" }),
    create(WorkspaceSchema, { id: "w4", label: "socket.io", path: "/c/socket.io" }),
  ];
  const agent = (name: string, workspaceId: string, status = AgentStatus.IDLE) =>
    create(AgentSchema, { name, workspaceId, status });

  it("marks a main session, never with a task, and joins a worktree's live run", () => {
    const out = agentRows(
      [agent("claude-r3", "w3"), agent("claude-ft-7", "w2", AgentStatus.WORKING), agent("claude-f10", "w1")],
      spaces,
      [
        run({ task: "FT-3", root: "/c/f10", ship: PhaseStatus.DONE, at: 5 }),
        run({ task: "FT-6", root: "/c/f10.FT-7-x", ship: PhaseStatus.DONE, at: 9 }),
        run({ task: "FT-7", root: "/c/f10.FT-7-x", at: 1 }),
      ],
      [],
    );
    expect(out.map((g) => [g.name, g.rows.map((r) => [r.name, r.main, r.task, r.status])])).toEqual([
      [
        "f10",
        [
          ["claude-f10", true, "", "idle"],
          ["claude-ft-7", false, "FT-7", "working"],
        ],
      ],
      ["r3", [["claude-r3", true, "", "idle"]]],
    ]);
  });

  it("keeps a main checkout with a dot in its name a main session", () => {
    const out = agentRows([agent("claude-io", "w4")], spaces, [run({ task: "S-1", root: "/c/socket.io", at: 1 })], []);
    expect(out[0].rows[0]).toMatchObject({ main: true, task: "" });
  });

  it("calls an agent with an open ask blocked", () => {
    const out = agentRows([agent("claude-ft-7", "w2", AgentStatus.IDLE)], spaces, [], [create(AskSchema, { agent: "claude-ft-7" })]);
    expect(out[0].rows[0].status).toBe("blocked");
  });

  const ask = (init: Partial<{ agent: string; worktree: string }>) =>
    create(AskSchema, { id: "k", agent: init.agent ?? "", labels: init.worktree ? { worktree: init.worktree } : {} });
  const at = (name: string, paneId: string, workspaceId: string) => create(AgentSchema, { name, paneId, workspaceId, status: AgentStatus.IDLE });
  const blocked = (list: ReturnType<typeof at>[], a: ReturnType<typeof ask>) =>
    agentRows(list, spaces, [], [a]).flatMap((g) => g.rows).filter((r) => r.status === "blocked").map((r) => r.pane);

  it("gives an ask to one agent alone", () => {
    const tree = "/c/f10.FT-7-x";
    const named = ask({ agent: "claude-ft-7", worktree: tree });
    // the name wins, also with a second attempt in the same worktree
    expect(blocked([at("claude-ft-7", "p1", "w2"), at("claude-ft-7-b", "p2", "w2")], named)).toEqual(["p1"]);
    // the host dropped the name: the only agent there, or the only one without a name
    expect(blocked([at("p1", "p1", "w2")], named)).toEqual(["p1"]);
    expect(blocked([at("p1", "p1", "w2"), at("claude-ft-7-b", "p2", "w2")], named)).toEqual(["p1"]);
    // nothing tells two unnamed ones apart
    expect(blocked([at("p1", "p1", "w2"), at("p2", "p2", "w2")], named)).toEqual([]);
    // a main checkout is shared, so there only the name counts
    expect(blocked([at("p1", "p1", "w1")], ask({ agent: "gone", worktree: "/c/f10" }))).toEqual([]);
  });

  it("calls a state the host has no word for unknown", () => {
    expect(agentRows([agent("a", "w2", AgentStatus.UNKNOWN), agent("b", "w2", AgentStatus.UNSPECIFIED)], spaces, [], [])[0].rows.map((r) => r.status)).toEqual(["unknown", "unknown"]);
  });

  it("groups by what an agent does, main sessions after tasks, and other projects last", () => {
    const all = agentRows(
      [
        agent("main", "w1", AgentStatus.IDLE),
        agent("idle", "w2", AgentStatus.IDLE),
        agent("mute", "w2", AgentStatus.UNKNOWN),
        agent("done", "w2", AgentStatus.DONE),
        agent("work", "w2", AgentStatus.WORKING),
        agent("asks", "w2", AgentStatus.IDLE),
        agent("other", "w3", AgentStatus.WORKING),
        agent("lost", "gone", AgentStatus.IDLE),
        agent("away", "w5", AgentStatus.IDLE),
      ],
      [...spaces, create(WorkspaceSchema, { id: "w5", label: "R-1", path: "/c/r3.R-1-x" })],
      [],
      [ask({ agent: "asks" })],
    );
    const groups = groupsOf(all, "/c/f10");
    expect(groups.map((g) => [g.title, g.rows.map((r) => r.name)])).toEqual([
      ["Needs you", ["asks"]],
      ["Working", ["work", "other"]],
      ["Done", ["done"]],
      ["Idle", ["idle", "main", "away", "lost"]],
      ["No answer", ["mute"]],
    ]);
    // the title of r3's main session names its project already
    expect(groups.flatMap((g) => g.rows).flatMap((r) => (r.place ? [[r.name, r.place]] : []))).toEqual([
      ["away", "In r3"],
      ["lost", "In no checkout"],
    ]);
  });
});

const row = (r: Partial<AgentRow>): AgentRow => ({
  pane: "p1", name: "claude-ft-7", label: "FT-7", root: "/c/f10.FT-7-x", status: "working", task: "FT-7", main: false, ...r,
});

describe("what an agent does now", () => {
  const { RUNNING, DONE, UPCOMING, FAILED } = PhaseStatus;
  it.each<[string, Partial<AgentRow>, string]>([
    ["a step", { run: run({ leaf: "implement" }) }, "Building"],
    ["a step with an argument", { run: run({ leaf: "review:local" }) }, "Reviewing"],
    ["a project's own label", { run: run({ leaf: "docs", place: 2, labels: ["", "Write the docs"] }) }, "At Write the docs"],
    ["a step nobody named", { run: run({ leaf: "docs" }) }, "At docs"],
    ["planning", { run: run({ plan: RUNNING, ship: UPCOMING }) }, "Planning"],
    ["writing the task", { run: run({ capture: RUNNING, plan: UPCOMING, ship: UPCOMING }) }, "Writing the task"],
    ["work outside the flow", { run: run({ ship: DONE }) }, "Between the steps of its flow"],
    ["a wait", { status: "idle", run: run({ wait: "FT-6", note: "waiting" }) }, "Waits for FT-6"],
    ["a run its batch does not finish", { status: "idle", run: run({ leaf: "implement", note: "it runs outside its halted batch" }) }, "Building"],
    ["a stop", { status: "idle", run: run({ ship: FAILED, note: "verify is red" }) }, "Stopped: verify is red"],
    ["a finished run", { status: "done", run: run({ ship: DONE }) }, "Its run is done"],
    ["a plan alone", { status: "idle", run: run({ ship: UPCOMING }) }, "Planned"],
    ["no run", { task: "", run: undefined }, "No task"],
    ["an unknown state", { status: "unknown", run: run({}) }, "Does not say what it is doing. It may wait for you in its terminal."],
  ])("tells %s", (_, r, words) => {
    expect(nowOf(row(r))).toBe(words);
  });

  it("counts an ask's questions", () => {
    const ask = (n: number) =>
      create(AskSchema, { askedAt: timestampFromDate(new Date()), questions: Array.from({ length: n }, (_, i) => create(QuestionSchema, { n: i + 1 })) });
    expect(nowOf(row({ ask: ask(1) }))).toBe("Asks you one question, just now");
    expect(nowOf(row({ ask: ask(0) }))).toBe("Asks you one question, just now");
    expect(nowOf(row({ ask: ask(2) }))).toBe("Asks you 2 questions, just now");
  });

  it("names the task, the main session, or the workspace", () => {
    expect(titleOf(row({ run: run({ title: "Sort the list" }) }))).toBe("Sort the list");
    expect(titleOf(row({ main: true, task: "", root: "/c/f10" }))).toBe("Main session of f10");
    expect(titleOf(row({ task: "", label: "scratch" }))).toBe("scratch");
  });

  it("counts a page's agents in a sentence", () => {
    expect(countLine([])).toBe("");
    const rows = (["blocked", "working", "working", "idle", "unknown"] as const).map((status) => row({ status }));
    expect(countLine(rows)).toBe("1 asks you something, 2 are working, 1 is idle, 1 gives no answer.");
  });

  it("counts the agents its groups list", () => {
    const spaces = [
      create(WorkspaceSchema, { id: "w1", label: "FT-7", path: "/c/f10.FT-7-x" }),
      create(WorkspaceSchema, { id: "w2", label: "scratch" }),
    ];
    const agent = (name: string, workspaceId: string, status: AgentStatus) => create(AgentSchema, { name, workspaceId, status });
    const all = agentRows([agent("a", "w1", AgentStatus.WORKING), agent("b", "w2", AgentStatus.WORKING), agent("c", "w2", AgentStatus.DONE)], spaces, [], []);
    const groups = groupsOf(all, "/c/f10");
    expect(countLine(groups.flatMap((g) => g.rows))).toBe("2 are working, 1 is done.");
    expect(groups.map((g) => [g.title, g.rows.length])).toEqual([["Working", 2], ["Done", 1]]);
  });
});

describe("the steps of a flow", () => {
  const steps = (s: ReturnType<typeof run>, asking = false) => flowOf(s, asking).map((x) => [x.name, x.kind, x.side, x.word].join("|"));
  const later = { step: "finish", state: "upcoming" };

  it("puts planning first, names a second PR step, and leaves out what is not in the flow", () => {
    const s = run({
      gates: [
        { step: "judge", judged: "plan", state: "done" },
        { step: "implement", state: "running" },
        { step: "pr", state: "upcoming" },
        { step: "demo", state: "skipped" },
        { step: "review", state: "not in this flow" },
        { step: "docs", label: "Write the docs", state: "upcoming" },
        { step: "pr", state: "upcoming" },
      ],
    });
    expect(steps(s)).toEqual([
      "Plan|done|none|Done",
      "Judge the plan|done|none|Done",
      "Build|now|agent|Now",
      "Open the PR|later|none|",
      "Demo|later|none|Skipped",
      "Write the docs|later|none|",
      "Update the PR|later|none|",
    ]);
  });

  it("marks the step yours when the run asks, wherever it stopped", () => {
    expect(steps(run({ gates: [{ step: "judge", judged: "change", state: "blocked" }, later] }), true)[1]).toBe("Judge the change|now|you|Waits for you");
    expect(steps(run({ plan: PhaseStatus.BLOCKED, gates: [later] }), true)[0]).toBe("Plan|now|you|Waits for you");
    expect(steps(run({ gates: [{ step: "implement", state: "failed" }] }))[1]).toBe("Build|now|wait|Stopped");
    expect(steps(run({ gates: [{ step: "implement", state: "waiting" }] }))[1]).toBe("Build|now|wait|Waits");
  });

  it.each<[string | undefined, string | undefined, string]>([
    ["settled", undefined, "Review|done|none|Done"],
    ["settled", "running", "Review|now|agent|Now"],
    ["settled", "upcoming", "Review|later|none|"],
    ["open", "settled", "Review|now|wait|Findings are open"],
    ["settled", "unknown", "Review|later|none|Not known"],
  ])("reads a review from its halves: %s and %s", (local, remote, want) => {
    const half = (state?: string) => (state ? { state } : undefined);
    expect(steps(run({ gates: [{ step: "review", local: half(local), remote: half(remote) }] }))[1]).toBe(want);
  });

  it("is empty for a run with no gates", () => {
    expect(steps(run({}))).toEqual([]);
  });
});

describe("an ask in words", () => {
  const answered = (answeredBy: AnswerSource, answer: string, n = 1) =>
    create(AskSchema, { answeredBy, answer, questions: Array.from({ length: n }, (_, i) => create(QuestionSchema, { n: i + 1 })) });

  it.each([
    [AnswerSource.PANE, "in the terminal"],
    [AnswerSource.ASKS, "with the inbox command"],
    [AnswerSource.SKILL, "in another session"],
    [AnswerSource.DRIVE, "when its batch was resumed"],
    [AnswerSource.API, "in f10 web"],
    [AnswerSource.CANCELLED, ""],
    [AnswerSource.UNSPECIFIED, ""],
  ])("says where %s was", (by, where) => {
    expect(answeredWhere(answered(by, "x"))).toBe(where);
  });

  it("quotes the answer, a lone one without its number", () => {
    expect(said(answered(AnswerSource.PANE, "1. merge now"))).toBe("You said: merge now");
    expect(said(answered(AnswerSource.PANE, "1. yes 2. no", 2))).toBe("You said: 1. yes 2. no");
    expect(said(answered(AnswerSource.CANCELLED, ""))).toBe("Closed, its batch was stopped");
  });

  it("splits an option at its first dash", () => {
    expect(choice("merge now - the app reads an empty volume - for a while")).toEqual({ label: "merge now", hint: "the app reads an empty volume - for a while" });
    expect(choice("re-plan")).toEqual({ label: "re-plan", hint: "" });
    expect(choice(" - odd")).toEqual({ label: " - odd", hint: "" });
  });
});

describe("an answered question", () => {
  it("knows the choice that was taken, and that own words are none", () => {
    const q = (answer: string) => create(QuestionSchema, { n: 1, options: ["merge now - it deploys", "wait"], answer });
    expect(chosen(q("Wait"))).toBe("wait");
    expect(chosen(q("merge now - it deploys"))).toBe("merge now - it deploys");
    expect(chosen(q("later"))).toBe("");
    expect(chosen(q(""))).toBe("");
  });

  it("is one line that counts the questions after the first", () => {
    const qs = ["Merge?", "Which port?", "Why?"].map((text, i) => create(QuestionSchema, { n: i + 1, text }));
    expect(firstQuestion(create(AskSchema, { questions: qs.slice(0, 1) }))).toBe("Merge?");
    expect(firstQuestion(create(AskSchema, { questions: qs }))).toBe("Merge? and 2 more");
    expect(firstQuestion(create(AskSchema, { text: "Odd" }))).toBe("Odd");
  });
});
