import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { AgentSchema, AgentStatus, WorkspaceSchema } from "../../../gen/agents/v1/agents_pb";
import { AnswerSource, type Ask, AskSchema, QuestionSchema } from "../../../gen/agents/v1/asks_pb";
import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import { GateSchema, PhaseStatus, RunSchema, RunStatusSchema } from "../../../gen/f10/v1/runs_pb";
import { P as procs } from "../api";
import { mount, q, settled, type, unmountAll } from "../kit/testing";
import { navigate, rename, route } from "../router";
import { caller } from "../session";
import { full } from "../shell/full";
import { agents, answeredAsks, api, asksError, openAsks, projectsRead, refreshAgents, refreshAsks, runs, setProject, workspaces } from "../store";
import { leave, leaving } from "../unsent";
import { Agents } from "../views/Agents";
import { Inbox } from "../views/Inbox";
import { TaskView } from "../views/Task";
import { TaskCardSchema } from "../../../gen/f10/v1/artifacts_pb";
import { drafts } from "./drafts";

const MAIN = "/c/f10";
const time = (minute: number) => timestampFromDate(new Date(Date.UTC(2026, 11, 29, 10, minute)));

type Q = [text: string, ...options: string[]];
/** choicesOf is what the daemon sends beside options it recorded with their hints. */
const choicesOf = (options: string[]) =>
  options.map((value) => {
    const [label, ...hint] = value.split(" - ");
    return { value, label, hint: hint.join(" - ") };
  });
const ask = (task: string, minute: number, ...qs: Q[]) =>
  create(AskSchema, {
    id: `root-${task}`,
    agent: `claude-${task.toLowerCase()}`,
    askedAt: time(minute),
    labels: { main: MAIN, task, worktree: `${MAIN}.${task}-x` },
    questions: qs.map(([text, ...options], i) => create(QuestionSchema, { n: i + 1, text, options, choices: choicesOf(options) })),
  });
const REUSE: Q = ["Reuse the plan?", "reuse - keeps it as it is", "re-plan"];
const SAW: Q = ["What did you see?"];

/** What the daemon holds. A test moves it and has the page read again. */
let open: Ask[];
let answered: Ask[];
let list: ReturnType<typeof agent>[];
const agent = (pane: string, workspaceId: string, status = AgentStatus.IDLE, name = `claude-${pane}`) =>
  create(AgentSchema, { name, paneId: pane, workspaceId, status });
const close = (a: Ask, by = AnswerSource.PANE) => {
  open = open.filter((x) => x !== a);
  answered = [create(AskSchema, { ...a, questions: a.questions.map((x, i) => ({ ...x, answer: i ? "" : "reuse" })), answer: "1. reuse", answeredBy: by, answeredAt: time(50), deliveredAt: time(50) })];
};

const button = (text: string) => [...document.querySelectorAll("button")].find((b) => b.textContent === text)!;
const radio = (value: string) => q<HTMLInputElement>(`input[value="${value}"]`);
const area = () => q<HTMLTextAreaElement>("textarea");
const notices = () => [...document.querySelectorAll(".f-notice")].map((n) => n.textContent);
let answer: ReturnType<typeof vi.spyOn>;

beforeEach(() => {
  open = [];
  answered = [];
  list = [];
  caller.value = create(CallerSchema, { local: true });
  setProject(MAIN);
  projectsRead.value = "ok";
  vi.spyOn(api.asks, "listAsks").mockImplementation((async () => ({ open: open.map((a) => ({ ...a })), answered })) as never);
  vi.spyOn(api.agents, "listAgents").mockImplementation((async () => ({ agents: [...list] })) as never);
  vi.spyOn(api.agents, "listWorkspaces").mockResolvedValue({
    workspaces: [
      create(WorkspaceSchema, { id: "w1", label: "f10", path: MAIN }),
      create(WorkspaceSchema, { id: "w7", label: "FT-7", path: `${MAIN}.FT-7-x` }),
      create(WorkspaceSchema, { id: "w8", label: "FT-8", path: `${MAIN}.FT-8-x` }),
    ],
  } as never);
  vi.spyOn(api.runs, "getRunStatus").mockResolvedValue({ runs: [], subtasks: [] } as never);
  answer = vi.spyOn(api.asks, "answerAsk").mockImplementation((async (req: { id: string }) => {
    open = open.filter((a) => a.id !== req.id);
    return { delivered: true };
  }) as never) as never;
});

afterEach(() => {
  unmountAll();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  drafts.value = new Map();
  openAsks.value = null;
  answeredAsks.value = [];
  asksError.value = "";
  agents.value = null;
  workspaces.value = [];
  runs.value = null;
  caller.value = null;
  projectsRead.value = "loading";
  leaving.value = "";
  rename("/");
  setProject("");
});

describe("an agent that waits in its terminal", () => {
  it("is among those that need you, and its message box is held", async () => {
    list = [agent("p7", "w7", AgentStatus.WAITING)];
    await refreshAgents();
    mount(<Agents />);
    await settled();
    expect(q(".f-group h3").textContent).toContain("Needs you");
    expect(q(".f-head p").textContent).toBe("1 waits in its terminal.");
    expect(q(".f-agentpanel .state").textContent).toBe("Needs you: Waits for you in its terminal, in workspace FT-7");
    await type(q<HTMLInputElement>(".f-send input"), "go on");
    expect(button("Send").disabled).toBe(true);
    expect(q(".f-send .note").textContent).toContain("would take a message as your answer");
    expect(document.querySelector(".f-ask")).toBeNull();
  });
});

describe("the background of a question", () => {
  it("stands above the first question, a line for each sentence, with its links", async () => {
    open = [create(AskSchema, { ...ask("FT-7", 1, REUSE), context: ["The checks are green.", "Log: https://example.com/run/4"] })];
    await refreshAsks();
    mount(<Inbox />);
    await settled();
    const lines = [...document.querySelectorAll(".f-background p")];
    expect(lines.map((p) => p.textContent)[0]).toBe("The checks are green.");
    expect(lines[1].querySelector("a")!.getAttribute("href")).toBe("https://example.com/run/4");
    expect(q(".f-background").compareDocumentPosition(q(".f-opts")) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });
});

describe("the inbox", () => {
  async function inbox() {
    await refreshAsks();
    mount(<Inbox />);
    await settled();
  }

  it("answers several questions of both kinds at once, each option sent whole", async () => {
    open = [ask("FT-7", 1, REUSE, SAW, ["Merge?", "yes", "no"])];
    await inbox();
    expect(q(".f-tabbed > .tab").textContent).toBe("Your answer is needed");
    expect(q(".f-head p").textContent).toBe("1 agent stopped and waits for your answer.");
    const first = q(".f-opt");
    expect(first.querySelector("b")!.textContent).toBe("reuse");
    expect(first.querySelector("small")!.textContent).toBe("Default: keeps it as it is");
    expect(radio("reuse - keeps it as it is").checked).toBe(true);

    // an empty text is stopped here, since the daemon would refuse it
    button("Send answers").click();
    await settled();
    expect(answer).not.toHaveBeenCalled();
    expect(q(".f-field.bad .note").textContent).toContain("Write an answer");

    await type(area(), "a red build");
    radio("no").click();
    await settled();
    button("Send answers").click();
    await settled();
    expect(answer).toHaveBeenCalledWith({
      id: "root-FT-7",
      answers: [
        { n: 1, value: "reuse - keeps it as it is" },
        { n: 2, value: "a red build" },
        { n: 3, value: "no" },
      ],
    });
    expect(q("form.f-ask")).toBeNull();
    expect(notices()).toEqual([]);
    expect(drafts.value.size).toBe(0);
    expect(q(".f-empty b").textContent).toBe("No agent waits for you");
    expect(document.activeElement?.textContent).toBe("Inbox");
  });

  it("keeps what is written through live updates, and starts the task's next question clean", async () => {
    open = [ask("FT-7", 1, REUSE, SAW)];
    await inbox();
    radio("re-plan").click();
    await type(area(), "half an ans");
    open = [create(AskSchema, { ...open[0], labels: { ...open[0].labels, batch: "12" } })];
    await refreshAsks();
    await settled();
    expect(q(".f-ask .head").textContent).toContain("batch 12");
    expect(radio("re-plan").checked).toBe(true);
    expect(area().value).toBe("half an ans");

    // the same id, asked later: both changes in one read
    open = [ask("FT-7", 9, REUSE, SAW)];
    await refreshAsks();
    await settled();
    expect(radio("re-plan").checked).toBe(false);
    expect(area().value).toBe("");
  });

  it("does not send an answer to a question that took the first one's place", async () => {
    open = [ask("FT-7", 1, SAW)];
    await inbox();
    await type(area(), "ship it");
    open = [ask("FT-7", 9, SAW)];
    button("Send answer").click();
    await settled();
    expect(answer).not.toHaveBeenCalled();
    expect(area().value).toBe("");
    expect(notices()[0]).toContain("Yours was not sent.");
    expect(notices()[0]).toContain("You wrote: ship it");
    button("Dismiss").click();
    await settled();
    expect(notices()).toEqual([]);
  });

  it("says when an ask was answered elsewhere, only to someone who was writing", async () => {
    open = [ask("FT-7", 1, REUSE), ask("FT-8", 2, REUSE)];
    await inbox();
    close(open[1]);
    await refreshAsks();
    await settled();
    expect(notices()).toEqual([]);
    expect(q(".f-answered .said").textContent).toBe("You said: reuse");
    expect(q(".f-answered .where").textContent).toContain("in the terminal");

    radio("re-plan").click();
    await settled();
    close(open[0]);
    await refreshAsks();
    await settled();
    expect(notices()[0]).toContain("FT-7: It was answered in the terminal. Yours was not sent.");
  });

  it("shows a refusal after the ask closed under its own send", async () => {
    open = [ask("FT-7", 1, SAW)];
    await inbox();
    await type(area(), "ship it");
    let fail!: (e: Error) => void;
    answer.mockImplementation((() => new Promise((_, no) => (fail = no))) as never);
    button("Send answer").click();
    await settled();
    // the event of the closed ask is read before the delivery fails
    close(open[0], AnswerSource.API);
    await refreshAsks();
    await settled();
    expect(q("form.f-ask")).toBeNull();
    expect(notices()).toEqual([]);
    fail(new Error("answer recorded, not delivered: no agent"));
    await settled();
    expect(notices()[0]).toContain("answer recorded, not delivered");
  });

  it("brings an ask that opened again back with its answer and the refusal", async () => {
    const mine = ask("FT-7", 1, SAW);
    open = [mine];
    await inbox();
    await type(area(), "ship it");
    let fail!: (e: Error) => void;
    answer.mockImplementation((() => new Promise((_, no) => (fail = no))) as never);
    button("Send answer").click();
    await settled();
    open = [];
    await refreshAsks();
    await settled();
    expect(q("form.f-ask")).toBeNull();
    open = [mine];
    fail(new Error("not delivered, the ask is open again"));
    await settled();
    expect(area().value).toBe("ship it");
    expect(area().disabled).toBe(false);
    expect(notices()).toHaveLength(1);
    expect(q("form.f-ask .f-notice").textContent).toContain("open again");
  });

  it("sends nothing when the open asks cannot be read", async () => {
    open = [ask("FT-7", 1, REUSE)];
    await inbox();
    vi.mocked(api.asks.listAsks).mockRejectedValue(new Error("no daemon"));
    button("Send answer").click();
    await settled();
    expect(answer).not.toHaveBeenCalled();
    expect(q("form.f-ask .f-notice").textContent).toContain("nothing was sent");
  });

  it("moves the focus to the next card once one is answered", async () => {
    open = [ask("FT-7", 1, REUSE), ask("FT-8", 2, REUSE)];
    await inbox();
    button("Send answer").focus();
    button("Send answer").click();
    await settled();
    expect(document.querySelectorAll("form.f-ask").length).toBe(1);
    expect(q("form.f-ask").contains(document.activeElement)).toBe(true);
  });

  it("offers a device that cannot answer no key", async () => {
    caller.value = create(CallerSchema, { procedures: [procs.listAsks] });
    open = [ask("FT-7", 1, REUSE)];
    await inbox();
    expect(q("form.f-ask button")).toBeNull();
    expect(q<HTMLFieldSetElement>("form.f-ask fieldset").disabled).toBe(true);
  });

  it("asks before an answer is lost, and drops it with the page", async () => {
    open = [ask("FT-7", 1, REUSE)];
    await inbox();
    radio("re-plan").click();
    await settled();
    leave("/start");
    expect(leaving.value).toBe("/start");
    unmountAll();
    await settled();
    expect(drafts.value.size).toBe(0);
  });

  it("keeps a failed answer's refusal on the task's card, which offers no answer by then", async () => {
    open = [ask("FT-7", 1, REUSE)];
    await refreshAsks();
    const mine = openAsks.value![0];
    drafts.value = new Map([["k", { ask: mine, values: {}, busy: false, error: "not delivered" }]]);
    openAsks.value = [];
    vi.spyOn(api.artifacts, "getTaskCard").mockResolvedValue({ card: create(TaskCardSchema, { task: { id: "FT-7" } }) } as never);
    vi.spyOn(api.tasks, "getTask").mockResolvedValue({} as never);
    vi.spyOn(api.now, "getNow").mockResolvedValue({} as never);
    mount(<TaskView root={MAIN} task="FT-7" />);
    await settled();
    expect(notices()[0]).toContain("not delivered");
  });
});

describe("the agents", () => {
  const working = create(RunStatusSchema, {
    run: create(RunSchema, { task: "FT-7", root: `${MAIN}.FT-7-x`, leaf: "implement", plan: PhaseStatus.DONE, ship: PhaseStatus.RUNNING }),
    shipment: { task: "FT-7", title: "Sort the list" },
  });
  const flow = create(RunStatusSchema, { ...working, gates: [create(GateSchema, { step: "implement", state: "running" }), create(GateSchema, { step: "finish", state: "upcoming" })] });

  async function page(address = "/agents") {
    navigate(address);
    await refreshAsks();
    mount(<Agents />);
    await settled();
  }
  const phone = (on = true) => vi.stubGlobal("matchMedia", () => ({ matches: on, addEventListener() {}, removeEventListener() {} }));
  const pick = async (pane: string) => {
    q<HTMLButtonElement>(`[data-pane="${pane}"]`).click();
    await settled();
  };
  const read = async () => {
    await refreshAgents();
    await settled();
  };
  const shown = () => q(".f-agentpanel h2").textContent;
  const box = () => q<HTMLInputElement>(".f-send input");
  const at = () => route.value.q.get("a");

  beforeEach(() => {
    phone(false);
    runs.value = [working];
    vi.mocked(api.runs.getRunStatus).mockResolvedValue({ runs: [flow], subtasks: [] } as never);
    list = [agent("main", "w1"), agent("seven", "w7", AgentStatus.WORKING), agent("eight", "w8")];
  });

  it("lists them by what they do, and shows the first with its flow", async () => {
    await page();
    expect([...document.querySelectorAll(".f-group h3")].map((h) => h.textContent)).toEqual(["Working 1", "Idle 2"]);
    expect(q(".f-head p").textContent).toBe("1 is working, 2 are idle.");
    expect(shown()).toBe("FT-7 Sort the list");
    expect(q(".f-agentpanel .state").textContent).toBe("Working: Building");
    expect([...document.querySelectorAll(".f-gates li")].map((l) => l.textContent)).toEqual(["PlanDone", "BuildNow", "Finish"]);
    expect(q("[aria-current=step]").textContent).toBe("BuildNow");
    expect(q('[data-pane="main"]').textContent).toBe("mainMain session of f10No task");
    expect(q('[data-pane="seven"]').getAttribute("aria-pressed")).toBe("true");
  });

  it("waits for the asks before it settles on an agent", async () => {
    open = [ask("FT-8", 1, REUSE)];
    navigate("/agents");
    mount(<Agents />);
    await settled();
    expect(shown()).toBe("FT-7 Sort the list");
    await refreshAsks();
    await settled();
    expect(shown()).toBe("FT-8");
  });

  it("reads no flow for the main session", async () => {
    await page("/agents?a=main");
    expect(shown()).toBe("Main session of f10");
    expect(api.runs.getRunStatus).not.toHaveBeenCalled();
    expect(q(".f-gates")).toBeNull();
  });

  it("keeps the last steps when a later read of the flow fails", async () => {
    await page();
    vi.mocked(api.runs.getRunStatus).mockRejectedValue(new Error("the tracker did not answer"));
    runs.value = [working];
    await settled();
    expect(q(".f-gates")).not.toBeNull();
    expect(notices()[0]).toContain("the tracker did not answer");
    expect(box()).not.toBeNull();
  });

  it("names a task whose title nobody read by its id, once", async () => {
    runs.value = [create(RunStatusSchema, { run: working.run })];
    await page();
    expect(q('[data-pane="seven"]').textContent).toBe("FT-7Building");
  });

  it("tells two main sessions apart by name", async () => {
    list = [agent("a", "w1"), agent("b", "w1")];
    await page();
    expect(q('[data-pane="b"] small').textContent).toBe("claude-b: No task");
  });

  it("keeps the panel and its text when the list is reordered, renamed or read without the agent once", async () => {
    await page();
    await type(box(), "look at");
    list = [agent("eight", "w8", AgentStatus.WORKING), agent("seven", "w7")];
    await read();
    expect(shown()).toBe("FT-7 Sort the list");
    // the host drops the name and lists the agent by its pane
    list = [agent("eight", "w8", AgentStatus.WORKING), agent("seven", "w7", AgentStatus.IDLE, "seven")];
    await read();
    expect(shown()).toBe("FT-7 Sort the list");
    list = [agent("eight", "w8", AgentStatus.WORKING)];
    await read();
    expect(shown()).toBe("FT-7 Sort the list");
    expect(box().value).toBe("look at");
    await read();
    expect(shown()).toBe("FT-8");
    // the text has no box any more, so a notice holds it
    expect(notices()[0]).toContain("The FT-7 agent is gone. Your message was not sent. You wrote: look at");
    button("Dismiss").click();
    await settled();
    expect(notices()).toEqual([]);
    leave("/start");
    expect(leaving.value).toBe("");
  });

  it("moves the address on with the panel, so an agent that comes back does not take it", async () => {
    await page("/agents?a=seven");
    list = [agent("eight", "w8")];
    await read();
    await read();
    expect(at()).toBe("eight");
    list = [agent("eight", "w8"), agent("seven", "w7", AgentStatus.WORKING)];
    await read();
    expect(shown()).toBe("FT-8");
  });

  it("keeps what is typed on while a message is being sent", async () => {
    let took!: (v: unknown) => void;
    vi.spyOn(api.agents, "sendText").mockImplementation((() => new Promise((r) => (took = r))) as never);
    await page();
    await type(box(), "one");
    button("Send").click();
    await settled();
    await type(box(), "one two");
    took({});
    await settled();
    expect(box().value).toBe("one two");
  });

  it("keeps a message for each agent, and asks before leaving loses one", async () => {
    const send = vi.spyOn(api.agents, "sendText").mockResolvedValue({} as never);
    await page();
    await type(box(), "/f10:status");
    await pick("main");
    expect(at()).toBe("main");
    expect(box().value).toBe("");
    leave("/start");
    expect(leaving.value).toBe("/start");
    leaving.value = "";

    await pick("seven");
    expect(box().value).toBe("/f10:status");
    q(".f-send").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    await settled();
    expect(send).toHaveBeenCalledWith({ name: "claude-seven", text: "/f10:status", submit: true });
    expect(box().value).toBe("");
    expect(notices()).toEqual(["Sent."]);
  });

  it("keeps a refused message", async () => {
    vi.spyOn(api.agents, "sendText").mockRejectedValue(new Error("no such agent"));
    await page();
    await type(box(), "hello");
    button("Send").click();
    await settled();
    expect(box().value).toBe("hello");
    expect(notices()[0]).toContain("no such agent");
  });

  it("asks in the box's place, and keeps the answer while another agent is shown", async () => {
    open = [ask("FT-7", 1, REUSE)];
    await page();
    expect(q(".f-group h3").textContent).toBe("Needs you 1");
    expect(q("[aria-current=step]").textContent).toBe("BuildWaits for you");
    expect(box()).toBeNull();
    radio("re-plan").click();
    await settled();
    await pick("main");
    expect(q("form.f-ask")).toBeNull();
    leave("/start");
    expect(leaving.value).toBe("/start");
    await pick("seven");
    expect(radio("re-plan").checked).toBe(true);
    button("Send answer").focus();
    button("Send answer").click();
    await settled();
    expect(answer).toHaveBeenCalledTimes(1);
    expect(box()).not.toBeNull();
    expect(document.activeElement).toBe(q(".f-agentpanel h2"));
  });

  it("shows each device what it may do", async () => {
    open = [ask("FT-7", 1, REUSE)];
    const may = [procs.listAgents, procs.listWorkspaces, procs.listAsks, procs.status];
    caller.value = create(CallerSchema, { procedures: may });
    await page();
    expect(box()).toBeNull();
    expect(q("form.f-ask button")).toBeNull();
    caller.value = create(CallerSchema, { procedures: [...may, procs.sendText] });
    await settled();
    expect(box()).not.toBeNull();
    expect(q("form.f-ask button")).toBeNull();
  });

  it("gives the panel the whole screen of a phone, and the list back", async () => {
    phone();
    await page("/agents");
    const root = q(".f-agentpage");
    expect(root.classList.contains("one")).toBe(false);
    expect(full.value).toBe(false);
    // no panel is up, so no row says it is shown
    expect(q("[aria-pressed=true]")).toBeNull();

    await pick("main");
    expect(root.classList.contains("one")).toBe(true);
    expect(full.value).toBe(true);
    expect(document.activeElement).toBe(q(".f-agentpanel h2"));
    await type(box(), "hello");

    // the browser's Back stays on the page, so it asks nothing about the text
    history.replaceState(null, "", "/agents");
    dispatchEvent(new PopStateEvent("popstate"));
    await settled();
    expect(leaving.value).toBe("");
    expect(root.classList.contains("one")).toBe(false);
    expect(full.value).toBe(false);
    expect(document.activeElement).toBe(q('[data-pane="main"]'));

    await pick("main");
    expect(box().value).toBe("hello");
    unmountAll();
    await settled();
    expect(full.value).toBe(false);
  });

  it("goes back to the list with its key, from the list or from a link", async () => {
    phone();
    await page("/agents?a=main");
    button("All agents").click();
    await settled();
    expect(at()).toBeNull();
    expect(document.activeElement).toBe(q('[data-pane="main"]'));

    const went = vi.spyOn(history, "back").mockImplementation(() => {});
    await pick("seven");
    button("All agents").click();
    expect(went).toHaveBeenCalledTimes(1);
  });

  it("shows the list for an address whose agent is gone", async () => {
    phone();
    await page("/agents?a=gone");
    expect(q(".f-agentpage").classList.contains("one")).toBe(false);
  });

  it("says when no agent runs", async () => {
    list = [];
    await page();
    expect(q(".f-empty b").textContent).toBe("No agent is running");
  });
});
