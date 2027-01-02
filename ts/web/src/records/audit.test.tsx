import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { AgentSchema, AgentStatus, WorkspaceSchema } from "../../../gen/agents/v1/agents_pb";
import { AskSchema, QuestionSchema } from "../../../gen/agents/v1/asks_pb";
import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import { AuditFrom, GetAuditWindowResponseSchema, RecordKind } from "../../../gen/f10/v1/records_pb";
import { ListSkillRunsResponseSchema, SkillRunSchema, SkillRunState } from "../../../gen/f10/v1/runs_pb";
import { AskCard } from "../agents/AskCard";
import { agentRows } from "../agents/rows";
import { nowOf, titleOf } from "../agents/words";
import { P as procs } from "../api";
import { mount, q, settled, type, unmountAll } from "../kit/testing";
import { askTitle } from "../notify";
import { caller } from "../session";
import { closePanel, panel } from "../shell/panels";
import { fromWords, RunAudit } from "../shell/RunAudit";
import { agents, api, setProject, skills } from "../store";
import { RecordsView } from "../views/Records";
import { known, knowing } from "../testing";

const P = "/code/widgets";

beforeEach(() => knowing(known("widgets"), known("gadgets")));
const TREE = "/c/widgets.audit-20260102-1200";
const REST = 340;

type Run = MessageInitShape<typeof SkillRunSchema>;
const run = (state: SkillRunState, o: Run = {}) =>
  create(SkillRunSchema, { skill: "audit", state, branch: "audit/x", worktree: TREE, agent: "audit-1", started: timestampFromDate(new Date()), ...o });

/** What the daemon holds. A test moves it and has the page read again. */
let runs: ReturnType<typeof run>[];
let blocked: string;
let list: ReturnType<typeof vi.spyOn>;
let look: ReturnType<typeof vi.spyOn>;
let start: ReturnType<typeof vi.spyOn>;

const holds = (o: MessageInitShape<typeof GetAuditWindowResponseSchema> = {}) =>
  create(GetAuditWindowResponseSchema, {
    from: AuditFrom.LAST_AUDIT,
    base: "aaaaaaa1111",
    head: "bbbbbbb2222",
    commits: 12,
    tasks: [{ id: "FT-1", title: "Name it" }],
    tasksTotal: 3,
    upkeep: 2,
    areas: [{ dir: "cli/x", added: 5, deleted: 1, commits: 2 }],
    areasTotal: 1,
    pain: ["cli/x: 3.0 review rounds vs 1.0"],
    ...o,
  });

beforeEach(() => {
  runs = [];
  blocked = "";
  caller.value = create(CallerSchema, { local: true });
  setProject(P);
  list = vi.spyOn(api.records, "listRecords").mockResolvedValue({ records: [], total: 0 } as never) as never;
  look = vi.spyOn(api.records, "getAuditWindow").mockImplementation((async () => holds()) as never) as never;
  start = vi.spyOn(api.runs, "startSkill").mockResolvedValue({ notes: [] } as never) as never;
  vi.spyOn(api.runs, "listSkillRuns").mockImplementation((async () => create(ListSkillRunsResponseSchema, { runs, skills: ["audit"], blocked })) as never);
  vi.spyOn(api.agents, "listAgents").mockResolvedValue({ agents: [create(AgentSchema, { name: "audit-1", paneId: "w1:p1", workspaceId: "w1" })] } as never);
  vi.spyOn(api.agents, "listWorkspaces").mockResolvedValue({ workspaces: [] } as never);
});

afterEach(() => {
  unmountAll();
  vi.useRealTimers();
  vi.restoreAllMocks();
  closePanel();
  skills.value = null;
  agents.value = null;
  caller.value = null;
  setProject("");
});

const button = (text: string) => [...document.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent === text)!;
const pick = async (value: string) => {
  q<HTMLInputElement>(`input[value="${value}"]`).click();
  await settled();
};
const text = () => document.body.textContent ?? "";

describe("the panel", () => {
  it("shows what the window holds before anything starts, then starts it", async () => {
    mount(<RunAudit project={P} />);
    await settled(REST);
    expect(q("[data-window]").textContent).toMatch(/12 commits, 3 tasks, 2 commits with no task.*Starts where the last audit ended, at aaaaaaa, and ends at bbbbbbb/);
    expect(q("[data-window]").textContent).toMatch(/FT-1.*and 2 more.*cli\/x \+5 -1 in 2 commits.*3\.0 review rounds/);
    expect(start).not.toHaveBeenCalled();
    button("Run the audit").click();
    await settled();
    expect(start.mock.lastCall![0]).toEqual({ project: P, skill: "audit", args: "" });
    expect(text()).toContain("The audit has started: since the last audit");
  });

  it("asks for each window as the skill takes it, and for none that is half typed", async () => {
    mount(<RunAudit project={P} />);
    await pick("ref");
    await settled(REST);
    expect(look).not.toHaveBeenCalled();
    expect(button("Run the audit").disabled).toBe(true);
    await type(q<HTMLInputElement>(".f-field input"), "v1.2");
    await settled(REST);
    expect(look.mock.lastCall![0]).toEqual({ project: P, window: "since v1.2" });
    await pick("all");
    await settled(REST);
    expect(look.mock.lastCall![0]).toEqual({ project: P, window: "all" });
    await pick("date");
    const day = q<HTMLInputElement>(".f-date input");
    await type(day, "2026-01-02");
    day.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true }));
    await settled(REST);
    expect(look.mock.lastCall![0]).toEqual({ project: P, window: "since 2026-01-02" });
  });

  it("drops what an older choice holds when it comes late", async () => {
    let late = (_: unknown) => {};
    look.mockImplementation(((r: { window: string }) => (r.window === "" ? new Promise((ok) => (late = ok)) : Promise.resolve(holds({ commits: 7 })))) as never);
    mount(<RunAudit project={P} />);
    await settled(REST);
    await pick("all");
    await settled(REST);
    late(holds({ commits: 99 }));
    await settled();
    expect(q("[data-window]").textContent).toContain("7 commits");
  });

  it("starts nothing over an empty window or one that names no commit", async () => {
    look.mockResolvedValue(holds({ commits: 0 }) as never);
    mount(<RunAudit project={P} />);
    await settled(REST);
    expect(text()).toContain("there is nothing to audit");
    expect(button("Run the audit").disabled).toBe(true);
    look.mockRejectedValue(new ConnectError("nope names no commit here", Code.InvalidArgument) as never);
    await pick("all");
    await settled(REST);
    expect(text()).toContain("nope names no commit here");
    expect(button("Run the audit").disabled).toBe(true);
  });

  it("says that no agent host runs and what to do, and still shows the window", async () => {
    blocked = "no Herdr session has registered with the daemon: run an f10 command inside Herdr";
    mount(<RunAudit project={P} />);
    await settled(REST);
    expect(q("[role=alert]").textContent).toContain("run an f10 command inside Herdr");
    expect(button("Run the audit").disabled).toBe(true);
    expect(q("[data-window]")).not.toBeNull();
  });

  it("says why a start was refused", async () => {
    start.mockRejectedValue(new ConnectError("this project has an audit already, and it is running", Code.FailedPrecondition) as never);
    mount(<RunAudit project={P} />);
    await settled(REST);
    button("Run the audit").click();
    await settled();
    expect(q(".f-answer").textContent).toContain("this project has an audit already");
  });

  it("says where a window starts", () => {
    const at = (from: AuditFrom, start = "", base = "aaaaaaa1111") => fromWords({ from, start, base });
    expect(at(AuditFrom.LAST_TAG, "v1")).toBe("Starts at the last tag, v1");
    expect(at(AuditFrom.REF, "v1")).toBe("Starts at v1, which is aaaaaaa");
    expect(at(AuditFrom.REF, "aaaaaaa1")).toBe("Starts at aaaaaaa1");
    expect(at(AuditFrom.DATE, "2026-01-02")).toBe("Starts before 2026-01-02, at aaaaaaa");
    expect(at(AuditFrom.DATE, "2020-01-02", "")).toContain("takes everything");
    expect(at(AuditFrom.START, "", "")).toBe("Takes everything");
  });
});

describe("the page", () => {
  const open = async (...now: ReturnType<typeof run>[]) => {
    runs = now;
    mount(<RecordsView project={P} kind={RecordKind.AUDIT} query="" />);
    await settled();
  };
  const row = () => q("[data-run]");

  it("opens the panel for a token that may start one, and has no key for another", async () => {
    await open();
    button("Run an audit").click();
    expect(panel.value).toBe("audit");
    unmountAll();
    caller.value = create(CallerSchema, { procedures: [procs.listRecords, procs.getRecord, procs.skillRuns] });
    await open(run(SkillRunState.REPORTED, { report: "a" }));
    expect(button("Run an audit")).toBeUndefined();
    expect(row().textContent).toContain("Done");
    expect(button("Close")).toBeUndefined();
  });

  it("says where a run is", async () => {
    await open(run(SkillRunState.WORKING, { step: "reviewers", args: "since v1" }));
    expect(row().textContent).toMatch(/Working.*Audit, since v1.*Reviewers read the code.*See its agent/);
    expect(button("Close")).toBeUndefined();
  });

  it("links an asking run to Notifications", async () => {
    await open(run(SkillRunState.ASKING, { ask: "k" }));
    expect(row().querySelector("a")!.getAttribute("href")).toBe("/widgets/notifications");
  });

  it("says at which part a run stopped and why, and keeps the way to its report", async () => {
    await open(run(SkillRunState.STOPPED, { step: "capture", why: "it reached a usage limit", report: "a" }));
    expect(row().textContent).toContain("It reached a usage limit. It was at: making the tasks");
    expect(row().querySelector("a")!.getAttribute("href")).toBe("/widgets/artifacts/audits/a");
  });

  it("reads the list again once a report is saved", async () => {
    await open(run(SkillRunState.WORKING));
    const before = list.mock.calls.length;
    skills.value = { project: P, res: create(ListSkillRunsResponseSchema, { runs: [run(SkillRunState.REPORTED, { report: "a" })] }) };
    await settled();
    expect(list.mock.calls.length).toBe(before + 1);
  });

  it("reads a run every few seconds until its report is in, a stopped one too", async () => {
    vi.useFakeTimers();
    const read = vi.mocked(api.runs.listSkillRuns);
    // stopped on a permission, which is given in its terminal
    runs = [run(SkillRunState.STOPPED)];
    mount(<RecordsView project={P} kind={RecordKind.AUDIT} query="" />);
    await vi.advanceTimersByTimeAsync(100);
    const first = read.mock.calls.length;
    runs = [run(SkillRunState.REPORTED, { report: "a" })];
    await vi.advanceTimersByTimeAsync(5000);
    expect(read.mock.calls.length).toBe(first + 1);
    await vi.advanceTimersByTimeAsync(15_000);
    expect(read.mock.calls.length).toBe(first + 1);
  });

  it("closes a run, and says what was kept", async () => {
    const close = vi.spyOn(api.runs, "closeSkill").mockImplementation((async () => {
      runs = [];
      return { kept: `kept ${TREE}: it holds uncommitted changes` };
    }) as never);
    await open(run(SkillRunState.STOPPED, { why: "its agent is gone" }));
    button("Close").click();
    await settled();
    expect(close.mock.lastCall![0]).toEqual({ project: P, skill: "audit" });
    expect(row()).toBeNull();
    expect(text()).toContain("it holds uncommitted changes");
  });
});

describe("its agent and its asks", () => {
  // a directory whose name says nothing, so the run alone tells it from a main session
  const root = "/c/elsewhere";
  const spaces = [create(WorkspaceSchema, { id: "w1", label: "audit/x", path: root })];
  const agent = create(AgentSchema, { name: "audit-1", paneId: "w1:p1", workspaceId: "w1", status: AgentStatus.WORKING });

  it("is the project's, with no task and no main session", () => {
    const [row] = agentRows([agent], spaces, [], [], [run(SkillRunState.WORKING, { worktree: root, step: "merge" })])[0].rows;
    expect(row).toMatchObject({ main: false, task: "" });
    expect(titleOf(row)).toBe("Audit, since the last audit");
    expect(nowOf(row)).toBe("Checking what they found");
    expect(agentRows([agent], spaces, [], [])[0].rows[0].main).toBe(true);
  });

  it("names an ask with no task by its skill", () => {
    const ask = create(AskSchema, { id: "k", agent: "audit-1", labels: { run: "audit", main: P }, questions: [create(QuestionSchema, { n: 1, text: "Go?", options: ["go", "stop"] })] });
    mount(<AskCard ask={ask} />);
    expect(q(".f-task a").textContent).toBe("Audit");
    expect(q(".f-task a").getAttribute("href")).toBe("/widgets/artifacts/audits");
    expect(askTitle(undefined, "", "audit")).toBe("The audit asks");
    expect(askTitle(undefined, "")).toBe("An agent asks");
  });
});
