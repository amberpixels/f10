import { create } from "@bufbuild/protobuf";
import { render } from "preact";
import { afterEach, describe, expect, it, vi } from "vitest";

import { timestampFromDate } from "@bufbuild/protobuf/wkt";

import { AgentSchema, AgentStatus, WorkspaceSchema } from "../../../gen/agents/v1/agents_pb";
import { AskSchema, QuestionSchema } from "../../../gen/agents/v1/asks_pb";
import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import { BoardFreshness, BoardSchema, BoardView, NextSchema, SourceSchema } from "../../../gen/f10/v1/board_pb";
import { PhaseStatus, RunSchema, RunStatusSchema } from "../../../gen/f10/v1/runs_pb";
import { startOfToday } from "../format";
import { caller } from "../session";
import { api, openAsks } from "../store";
import { AgentCard, agentRows } from "./Agents";
import { loadBoard, NextLine, staleLine } from "./Board";
import { AskForm, initialAnswers } from "./Inbox";
import { startReply, taskList } from "./Start";
import { groups, RunCard, runState } from "./Status";

const ask = create(AskSchema, {
  id: "k1",
  agent: "claude-ft-1",
  labels: { task: "FT-1" },
  questions: [
    create(QuestionSchema, { n: 1, text: "Reuse the plan?", options: ["reuse", "re-plan"] }),
    create(QuestionSchema, { n: 2, text: "What did you see?", options: [] }),
  ],
});

function mount(node: preact.ComponentChild) {
  const root = document.createElement("div");
  document.body.append(root);
  render(node, root);
  return root;
}

describe("AskForm", () => {
  it("preselects each default and sends answers by number", async () => {
    expect(initialAnswers(ask)).toEqual({ 1: "reuse", 2: "" });

    const send = vi.fn(async () => true);
    const root = mount(<AskForm ask={ask} canAnswer send={send} />);

    const checked = root.querySelector<HTMLInputElement>("input[type=radio]:checked");
    expect(checked?.value).toBe("reuse");

    const text = root.querySelector("textarea")!;
    text.value = "a red build";
    text.dispatchEvent(new Event("input", { bubbles: true }));

    root.querySelector<HTMLInputElement>("input[value=re-plan]")!.click();
    await new Promise((r) => setTimeout(r));

    root.querySelector("form")!.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    await new Promise((r) => setTimeout(r));

    expect(send).toHaveBeenCalledWith("k1", [
      { n: 1, value: "re-plan" },
      { n: 2, value: "a red build" },
    ]);
  });

  it("offers no Answer button to a token that cannot answer", () => {
    const root = mount(<AskForm ask={ask} canAnswer={false} send={vi.fn()} />);
    expect(root.querySelector("button")).toBeNull();
    expect(root.textContent).toContain("cannot answer");
  });
});

type RunInit = { task?: string; root: string; ask?: string; skill?: string; at?: number; ship?: PhaseStatus; note?: string };

const run = (r: RunInit) =>
  create(RunStatusSchema, {
    run: create(RunSchema, {
      task: r.task ?? "",
      root: r.root,
      ask: r.ask ?? "",
      skill: r.skill ?? "",
      note: r.note ?? "",
      session: `${r.task ?? r.skill}-${r.at ?? 0}`,
      capture: PhaseStatus.DONE,
      plan: PhaseStatus.DONE,
      ship: r.ship ?? PhaseStatus.RUNNING,
      updated: timestampFromDate(new Date(Date.UTC(2026, 11, 17, r.at ?? 0))),
    }),
  });

describe("runState", () => {
  it("reads an ask, a halt, a running phase and a finish", () => {
    expect(runState(run({ task: "A", root: "/c/p", ask: "1. go? [yes]" }))).toBe("waiting");
    expect(runState(run({ task: "A", root: "/c/p", ship: PhaseStatus.FAILED }))).toBe("stopped");
    expect(runState(run({ task: "A", root: "/c/p", note: "waiting on review" }))).toBe("stopped");
    expect(runState(run({ task: "A", root: "/c/p" }))).toBe("running");
    expect(runState(run({ task: "A", root: "/c/p", ship: PhaseStatus.DONE }))).toBe("done");
  });
});

describe("groups", () => {
  const shape = (list: ReturnType<typeof groups>) =>
    list.map((g) => [g.project, g.live.map((s) => s.run?.task || s.run?.skill), g.done.map((s) => s.run?.task)]);

  it("drops a run with no task unless it asks", () => {
    const out = groups([
      run({ skill: "capture", root: "/c/f10", ship: PhaseStatus.DONE }),
      run({ skill: "plan", root: "/c/f10", ask: "1. which task? [FT-1]" }),
    ]);
    expect(shape(out)).toEqual([["f10", ["plan"], []]]);
  });

  it("orders live runs by state and folds done runs newest first", () => {
    const out = groups([
      run({ task: "FT-1", root: "/c/f10.FT-1-x", ship: PhaseStatus.DONE, at: 1 }),
      run({ task: "FT-2", root: "/c/f10.FT-2-x", ship: PhaseStatus.BLOCKED, at: 2 }),
      run({ task: "FT-3", root: "/c/f10.FT-3-x", at: 3 }),
      run({ task: "FT-4", root: "/c/f10.FT-4-x", ask: "1. go? [yes]", at: 4 }),
      run({ task: "FT-5", root: "/c/f10.FT-5-x", ship: PhaseStatus.DONE, at: 5 }),
    ]);
    expect(shape(out)).toEqual([["f10", ["FT-4", "FT-3", "FT-2"], ["FT-5", "FT-1"]]]);
  });

  it("puts projects with live runs first, the latest first", () => {
    const out = groups([
      run({ task: "A-1", root: "/c/alpha.A-1-x", ship: PhaseStatus.DONE, at: 9 }),
      run({ task: "W-1", root: "/c/westside.W-1-x", at: 2 }),
      run({ task: "F-1", root: "/c/f10.F-1-x", at: 3 }),
    ]);
    expect(out.map((g) => g.project)).toEqual(["f10", "westside", "alpha"]);
  });
});

describe("NextLine", () => {
  it("shows the command when a next has no text", () => {
    const root = mount(<NextLine next={create(NextSchema, { command: "f10 start FT-820" })} />);
    expect(root.textContent).toBe("Next: f10 start FT-820");
    const both = mount(<NextLine next={create(NextSchema, { command: "x", text: "start it" })} />);
    expect(both.textContent).toBe("Next: start it");
  });
});

describe("loadBoard", () => {
  const now = new Date("2026-12-28T12:00:00Z");
  const boardAt = (at: string, key: string) =>
    create(BoardSchema, { generatedAt: timestampFromDate(new Date(at)), rows: [{ key }] });
  const saved = boardAt("2026-12-28T11:00:00Z", "saved");
  const full = boardAt("2026-12-28T12:00:00Z", "full");

  it("shows the saved board, then the full read in its place", async () => {
    const asked: (BoardFreshness | undefined)[] = [];
    const shown: [string | undefined, boolean][] = [];
    await loadBoard(
      async (req) => {
        asked.push(req.freshness);
        return { board: req.freshness === BoardFreshness.SAVED ? saved : full };
      },
      "p",
      BoardView.STATE,
      (b, refreshing) => shown.push([b?.rows[0]?.key, refreshing]),
      () => now.getTime(),
    );
    expect(asked).toEqual([BoardFreshness.SAVED, undefined]);
    expect(shown).toEqual([
      ["saved", true],
      ["full", false],
    ]);
  });

  it("keeps the saved board when the refresh fails", async () => {
    const shown: (string | undefined)[] = [];
    const load = loadBoard(
      async (req) => {
        if (req.freshness !== BoardFreshness.SAVED) throw new Error("host down");
        return { board: saved };
      },
      "p",
      BoardView.STATE,
      (b) => shown.push(b?.rows[0]?.key),
      () => now.getTime(),
    );
    await expect(load).rejects.toThrow("host down");
    expect(shown).toEqual(["saved"]);
  });

  it("reads once when the saved answer is a board just read", async () => {
    const get = vi.fn(async () => ({ board: full }));
    await loadBoard(get, "p", BoardView.STATE, () => {}, () => now.getTime());
    expect(get).toHaveBeenCalledTimes(1);
  });

  it("reads the changes view once, with no saved board to ask for", async () => {
    const get = vi.fn(async () => ({ board: full }));
    await loadBoard(get, "p", BoardView.CHANGES, () => {}, () => now.getTime());
    expect(get).toHaveBeenCalledWith({ project: "p", view: BoardView.CHANGES });
  });

  it("says a failed source shows what it read earlier", () => {
    const s = create(SourceSchema, {
      name: "host",
      error: "HTTP 502",
      stale: true,
      readAt: timestampFromDate(new Date(Date.now() - 5 * 60_000)),
    });
    expect(staleLine(s)).toBe("host failed: HTTP 502 · showing what it read 5m ago");
    expect(staleLine(create(SourceSchema, { name: "host", error: "HTTP 502" }))).toBe("host failed: HTTP 502");
  });
});

describe("startOfToday", () => {
  it("is local midnight of the same day", () => {
    const d = startOfToday(new Date(2026, 11, 17, 8, 41, 5));
    expect([d.getFullYear(), d.getMonth(), d.getDate(), d.getHours(), d.getMinutes()]).toEqual([2026, 11, 17, 0, 0]);
  });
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
    expect(out.map((g) => [g.project, g.rows.map((r) => [r.name, r.main, r.task, r.status])])).toEqual([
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
});

describe("AgentCard", () => {
  const row = { name: "claude-f10", label: "f10", root: "/c/f10", status: "idle", task: "", main: true };

  it("hides the send box from a token without steer", () => {
    const root = mount(<AgentCard row={row} canSend={false} />);
    expect(root.querySelector("form")).toBeNull();
    expect(root.textContent).toContain("main session");
  });

  it("sends the text as a prompt", async () => {
    const send = vi.spyOn(api.agents, "sendText").mockResolvedValue({} as never);
    const root = mount(<AgentCard row={row} canSend />);
    const input = root.querySelector("input")!;
    input.value = "/f10:status";
    input.dispatchEvent(new Event("input", { bubbles: true }));
    await new Promise((r) => setTimeout(r));
    root.querySelector("form")!.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    await new Promise((r) => setTimeout(r));
    expect(send).toHaveBeenCalledWith({ name: "claude-f10", text: "/f10:status", submit: true });
  });
});

describe("RunCard", () => {
  const asking = create(RunStatusSchema, {
    run: create(RunSchema, { task: "FT-1+FT-2", root: "/c/f10.FT-1-x", ask: "1. Reuse the plan? [reuse | re-plan]" }),
  });
  const inboxAsk = create(AskSchema, {
    ...ask,
    labels: { task: "FT-1", worktree: "/c/f10.FT-1-x", root: "/c/f10/.f10" },
  });

  afterEach(() => {
    caller.value = null;
    openAsks.value = null;
  });

  it("answers the run's open ask in place", () => {
    caller.value = create(CallerSchema, { local: true });
    openAsks.value = [inboxAsk];
    const root = mount(<RunCard status={asking} />);
    expect(root.querySelector("form.ask input[value=re-plan]")).not.toBeNull();
    expect(root.querySelector("button[type=submit]")).not.toBeNull();
    expect(root.querySelector('a[href="/inbox"]')).toBeNull();
  });

  it("links to the Inbox with no matching ask or no answer scope", () => {
    caller.value = create(CallerSchema, { local: true });
    openAsks.value = [create(AskSchema, { ...inboxAsk, labels: { task: "FT-9", worktree: "/c/f10.FT-9-y" } })];
    let root = mount(<RunCard status={asking} />);
    expect(root.querySelector("form")).toBeNull();
    expect(root.querySelector('a[href="/inbox"]')).not.toBeNull();

    caller.value = create(CallerSchema, { procedures: [] });
    openAsks.value = [inboxAsk];
    root = mount(<RunCard status={asking} />);
    expect(root.querySelector("form")).toBeNull();
    expect(root.querySelector('a[href="/inbox"]')).not.toBeNull();
  });
});

describe("taskList", () => {
  it("reads entries and a range", () => {
    expect(taskList("FT-1  FT-2")).toEqual({ ids: ["FT-1", "FT-2"], range: false });
    expect(taskList("FT-1 -- FT-2")).toEqual({ ids: ["FT-1", "FT-2"], range: true });
  });
  it("passes an order through whole, for the daemon to parse", () => {
    expect(taskList("FT-1,FT-2 FT-3@FT-1")).toEqual({ ids: ["FT-1,FT-2", "FT-3@FT-1"], range: false });
    expect(taskList("FT-1+FT-2:opus FT-4@FT-1@FT-3")).toEqual({ ids: ["FT-1+FT-2:opus", "FT-4@FT-1@FT-3"], range: false });
  });
});

describe("startReply", () => {
  it("tells a joined batch from a started one and a discussion", () => {
    const r = { batch: 4, attached: true, task: "", branch: "" };
    expect(startReply(r, "FT-1")).toBe("Joined batch 4");
    expect(startReply({ ...r, attached: false }, "FT-1 FT-2")).toBe("Batch 4 runs FT-1 FT-2");
    expect(startReply({ batch: 0, attached: false, task: "FT-1", branch: "FT-1/x" }, "FT-1")).toBe(
      "Started FT-1 on FT-1/x",
    );
  });
});
