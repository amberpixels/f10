import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { AgentSchema, AgentStatus } from "../../../gen/agents/v1/agents_pb";
import { EventSchema } from "../../../gen/f10/v1/events_pb";
import { AnswerSource, AskSchema, QuestionSchema } from "../../../gen/agents/v1/asks_pb";
import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import { PhaseStatus, RunSchema, RunStatusSchema } from "../../../gen/f10/v1/runs_pb";
import { TaskCardSchema } from "../../../gen/f10/v1/artifacts_pb";
import { ProgressSchema } from "../../../gen/f10/v1/board_pb";
import { mount, q, settled, unmountAll } from "../kit/testing";
import { rename } from "../router";
import { caller } from "../session";
import { PanelHost } from "../shell/PanelHost";
import { answeredAsks, api, agents, boardChanged, onEvent, openAsks, projectsRead, refreshAgents, refreshAsks, refreshRuns, runs, setProject, workspaces } from "../store";
import { known, knowing } from "../testing";
import { Inbox } from "../views/Inbox";
import { TaskView } from "../views/Task";
import { optionsOf } from "./AskCard";

const MAIN = "/code/f10";
const at = (minute: number) => timestampFromDate(new Date(Date.UTC(2026, 11, 29, 10, minute)));

const answered = (minute: number, text: string, answer: string, o: MessageInitShape<typeof AskSchema> = {}) =>
  create(AskSchema, {
    id: "root-FT-7",
    askedAt: at(minute),
    answeredAt: at(minute + 1),
    deliveredAt: at(minute + 1),
    answeredBy: AnswerSource.API,
    labels: { main: MAIN, task: "FT-7" },
    questions: [create(QuestionSchema, { n: 1, text, options: ["merge now - it deploys", "wait"], choices: [{ value: "merge now - it deploys", label: "merge now", hint: "it deploys" }, { value: "wait", label: "wait" }], answer })],
    answer: `1. ${answer}`,
    ...o,
  });

const rows = () => [...document.querySelectorAll<HTMLButtonElement>(".f-answeredrows button")];
const panel = () => document.querySelector(".f-drawer");
const press = async (el: Element, key: string) => {
  el.dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true }));
  await settled(20);
};

beforeEach(() => {
  caller.value = create(CallerSchema, { local: true });
  knowing(known("f10"));
  setProject(MAIN);
  vi.spyOn(api.asks, "listAsks").mockResolvedValue({ open: [], answered: [] } as never);
  vi.spyOn(api.runs, "getRunStatus").mockResolvedValue({ runs: [], subtasks: [] } as never);
  vi.spyOn(api.tasks, "getTask").mockResolvedValue({} as never);
  vi.spyOn(api.now, "getNow").mockResolvedValue({} as never);
});

afterEach(() => {
  unmountAll();
  vi.useRealTimers();
  vi.restoreAllMocks();
  openAsks.value = null;
  answeredAsks.value = [];
  agents.value = null;
  workspaces.value = [];
  runs.value = null;
  caller.value = null;
  projectsRead.value = "loading";
  rename("/");
  setProject("");
});

describe("an answered question", () => {
  const list = [answered(1, "First?", "wait"), answered(5, "Merge it?", "merge now - it deploys")];

  it("is a row each, two of one task too, the newest first", async () => {
    openAsks.value = [];
    answeredAsks.value = list;
    mount(<Inbox />);
    await settled();
    expect(rows().map((r) => r.querySelector("b")!.textContent)).toEqual(["Merge it?", "First?"]);
    expect(rows()[1].querySelector(".said")!.textContent).toBe("You said: wait");
    expect(rows()[1].querySelector(".where")!.textContent).toContain("FT-7");
  });

  it("opens in full, and Escape gives the focus back to its row", async () => {
    openAsks.value = [];
    answeredAsks.value = list;
    mount(<><Inbox /><PanelHost /></>);
    await settled();
    rows()[0].focus();
    rows()[0].click();
    await settled(20);
    expect(panel()!.querySelector("h3")!.textContent).toBe("Merge it?");
    expect(panel()!.querySelectorAll(".f-opt").length).toBe(2);
    expect(panel()!.querySelector(".f-opt.on")!.textContent).toContain("merge now");
    expect(panel()!.querySelector(".f-opt.on small")!.textContent).toBe("Default: it deploys");
    expect(panel()!.textContent).toContain("The agent got it");
    expect(panel()!.querySelector("a")!.getAttribute("href")).toBe("/f10/tasks/FT-7");
    expect(panel()!.querySelectorAll("input, textarea, form").length).toBe(0);

    // a live read brings other rows, and the panel keeps its question
    answeredAsks.value = [answered(9, "Another?", "wait")];
    await settled();
    expect(panel()!.querySelector("h3")!.textContent).toBe("Merge it?");
    answeredAsks.value = list;
    await settled();

    await press(panel()!, "Escape");
    expect(panel()).toBeNull();
    await vi.waitFor(() => expect(document.activeElement?.textContent).toContain("Merge it?"));
  });

  it("shows own words, and says that a stopped batch got no answer", async () => {
    openAsks.value = [];
    answeredAsks.value = [
      answered(1, "Merge?", "", { answer: "after lunch", deliveredAt: undefined }),
      answered(5, "Go on?", "", { answer: "", answeredBy: AnswerSource.CANCELLED, deliveredAt: undefined }),
    ];
    mount(<><Inbox /><PanelHost /></>);
    await settled();
    expect(rows()[0].textContent).toContain("Closed, its batch was stopped");
    expect(rows()[0].textContent).not.toContain("Not delivered");
    rows()[0].click();
    await settled(20);
    expect(panel()!.textContent).toContain("Nobody answered this");
    expect(panel()!.querySelector(".f-opt.on")).toBeNull();
    await press(panel()!, "Escape");

    rows()[1].click();
    await settled(20);
    expect(panel()!.querySelector("blockquote")!.textContent).toContain("after lunch");
    expect(panel()!.textContent).toContain("Not delivered to the agent yet");
  });

  it("stands on its task's page, which has no section with none", async () => {
    const read = vi.spyOn(api.artifacts, "getTaskCard").mockResolvedValue({ card: create(TaskCardSchema, { task: { id: "FT-7" }, questions: list }) } as never);
    mount(<TaskView root={MAIN} task="FT-7" />);
    await settled(20);
    expect([...document.querySelectorAll("h2")].map((h) => h.textContent)).toContain("Questions");
    expect(rows().length).toBe(2);
    unmountAll();

    read.mockResolvedValue({ card: create(TaskCardSchema, { task: { id: "FT-7" } }) } as never);
    mount(<TaskView root={MAIN} task="FT-7" />);
    await settled(20);
    expect([...document.querySelectorAll("h2")].map((h) => h.textContent)).not.toContain("Questions");
  });
});

describe("a question the run still holds", () => {
  const run = (o: object) => create(RunStatusSchema, { run: create(RunSchema, { root: MAIN, task: "FT-7", ship: PhaseStatus.BLOCKED, ask: "1. Merge?", ...o }) });

  it("is not asked for on the task's page once the board says otherwise", async () => {
    vi.mocked(api.runs.getRunStatus).mockResolvedValue({ runs: [run({})], subtasks: [] } as never);
    vi.spyOn(api.artifacts, "getTaskCard").mockResolvedValue({
      card: create(TaskCardSchema, { task: { id: "FT-7" }, progress: create(ProgressSchema, { step: "built", mover: "agent", move: "takes your answer" }) }),
    } as never);
    mount(<TaskView root={MAIN} task="FT-7" />);
    await settled(20);
    expect(q(".f-move").textContent).toContain("akes your answer");
    expect(document.body.textContent).not.toContain("Answer it in the Inbox");
  });

  it("moves the board when a run or an ask did with no event, and only then", async () => {
    vi.useFakeTimers();
    const get = vi.mocked(api.runs.getRunStatus).mockResolvedValue({ runs: [run({})] } as never);
    const asks = vi.mocked(api.asks.listAsks).mockResolvedValue({ open: [answered(1, "Go?", "")], answered: [] } as never);
    await refreshRuns();
    await refreshAsks();
    await vi.advanceTimersByTimeAsync(3000);
    const before = boardChanged.value;
    const shown = runs.value;

    await refreshRuns(true);
    await refreshAsks();
    await vi.advanceTimersByTimeAsync(3000);
    expect(boardChanged.value).toBe(before);
    expect(runs.value).toBe(shown);

    get.mockResolvedValue({ runs: [] } as never);
    asks.mockResolvedValue({ open: [], answered: [] } as never);
    await refreshRuns(true);
    await refreshAsks();
    await vi.advanceTimersByTimeAsync(3000);
    expect(boardChanged.value).toBe(before + 1);
    expect(runs.value).toEqual([]);
  });

  it("moves the board when an agent began to wait in its terminal, by an event or with none", async () => {
    vi.useFakeTimers();
    const at = (status: AgentStatus) => ({ agents: [create(AgentSchema, { name: "a", paneId: "p1", status })] }) as never;
    const list = vi.spyOn(api.agents, "listAgents").mockResolvedValue(at(AgentStatus.WORKING));
    vi.spyOn(api.agents, "listWorkspaces").mockResolvedValue({ workspaces: [] } as never);
    await refreshAgents();
    list.mockResolvedValue(at(AgentStatus.IDLE));
    await refreshAgents();
    await vi.advanceTimersByTimeAsync(3000);
    const before = boardChanged.value;
    list.mockResolvedValue(at(AgentStatus.WAITING));
    await refreshAgents();
    await vi.advanceTimersByTimeAsync(3000);
    expect(boardChanged.value).toBe(before + 1);

    const wait = (reason: string) => create(EventSchema, { kind: "wait_started", payload: { case: "waitStarted", value: { reason } } });
    onEvent(wait("turn"));
    await vi.advanceTimersByTimeAsync(3000);
    expect(boardChanged.value).toBe(before + 1);
    onEvent(wait("permission"));
    await vi.advanceTimersByTimeAsync(3000);
    expect(boardChanged.value).toBe(before + 2);

    // one that closed leaves its task with nobody to send to
    list.mockResolvedValue({ agents: [] } as never);
    await refreshAgents();
    await vi.advanceTimersByTimeAsync(3000);
    expect(boardChanged.value).toBe(before + 3);
  });

  it("reads an open task's card again when only the agent host says that its agent waits", async () => {
    const at = (status: AgentStatus) => ({ agents: [create(AgentSchema, { name: "a", paneId: "p1", status })] }) as never;
    const list = vi.spyOn(api.agents, "listAgents").mockResolvedValue(at(AgentStatus.WORKING));
    vi.spyOn(api.agents, "listWorkspaces").mockResolvedValue({ workspaces: [] } as never);
    const read = vi.spyOn(api.artifacts, "getTaskCard").mockResolvedValue({ card: create(TaskCardSchema, { task: { id: "FT-7" } }) } as never);
    await refreshAgents();
    mount(<TaskView root={MAIN} task="FT-7" />);
    await settled(20);
    const before = read.mock.calls.length;
    list.mockResolvedValue(at(AgentStatus.WAITING));
    await refreshAgents();
    await vi.waitFor(() => expect(read.mock.calls.length).toBe(before + 1), 3000);
  });
});

it("shows an option whole where its parts were not kept, as in a question from before", () => {
  const q = create(QuestionSchema, { n: 1, text: "Merge?", options: ["merge now - it deploys", "wait"] });
  expect(optionsOf(q)).toEqual([
    { value: "merge now - it deploys", label: "merge now - it deploys", hint: "Default" },
    { value: "wait", label: "wait", hint: undefined },
  ]);
});
