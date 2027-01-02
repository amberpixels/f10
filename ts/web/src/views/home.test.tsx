import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { ConnectError } from "@connectrpc/connect";
import "preact/compat";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { type Ask, AskSchema, QuestionSchema } from "../../../gen/agents/v1/asks_pb";
import { BundleMemberSchema, ProgressSchema } from "../../../gen/f10/v1/board_pb";
import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import { type Day, DayCandidateSchema, DaySchema, DayTaskSchema, DayTaskState } from "../../../gen/f10/v1/day_pb";
import type { NowSchema } from "../../../gen/f10/v1/now_pb";
import { DashboardPageSchema, DashboardSchema } from "../../../gen/f10/v1/projects_pb";
import { ListServicesResponseSchema, OutsideServerSchema, ServiceRunSchema, ServiceState } from "../../../gen/f10/v1/services_pb";
import { TaskRefSchema } from "../../../gen/f10/v1/tasks_pb";
import { AskCards } from "../agents/AskCards";
import { drafts } from "../agents/drafts";
import { P as procs } from "../api";
import { dashboard } from "../custom/look";
import { mount, press, settled, type as typeIn, unmountAll } from "../kit/testing";
import { timelineView } from "../now/view";
import { nowOf } from "../nowOf";
import { caller } from "../session";
import { asksWaiting } from "../shell/counts";
import { keysNow } from "../shell/keys";
import { answeredAsks, api, asksError, boardChanged, dayChanged, openAsks, servers, setProject } from "../store";
import { known, knowing } from "../testing";
import { NowView } from "./Now";

const P = "/code/widgets";

const ref = (id: string) => create(TaskRefSchema, { id, title: `Title ${id}` });
const you = (move = "review it") => create(ProgressSchema, { step: "built", mover: "person", viewer: true, move });
const agent = (move = "at review") => create(ProgressSchema, { step: "built", mover: "agent", move });
const asks = () => you("answer the question");
const task = (id: string, o: MessageInitShape<typeof DayTaskSchema> = {}) => create(DayTaskSchema, { task: ref(id), state: DayTaskState.PLANNED, progress: you(), ...o });
const done = (id: string) => task(id, { state: DayTaskState.FINISHED, progress: create(ProgressSchema, { step: "done" }) });
const day = (...tasks: Day["tasks"]) => create(DaySchema, { tasks, next: "FT-2" });
const ask = (id: string, minute: number, o: MessageInitShape<typeof AskSchema> = {}): Ask =>
  create(AskSchema, {
    id: `ask-${id}-${minute}`,
    agent: `claude-${id}`,
    askedAt: timestampFromDate(new Date(Date.UTC(2027, 0, 2, 9, minute))),
    labels: { main: P, task: id },
    questions: [create(QuestionSchema, { n: 1, text: `What about ${id}?` })],
    ...o,
  });

let getNow: ReturnType<typeof vi.spyOn>;

/** answers sets what the next reads of Now give. */
const answers = (d: Day, more: MessageInitShape<typeof NowSchema> = {}) => getNow.mockResolvedValue({ now: nowOf(d, more) } as never);

async function open(d: Day, more: MessageInitShape<typeof NowSchema> = {}, procedures?: string[]) {
  caller.value = create(CallerSchema, procedures ? { token: "phone", procedures } : { local: true });
  answers(d, more);
  const root = mount(<NowView project={P} />);
  await settled();
  return root;
}

const q = <T extends HTMLElement = HTMLElement>(of: string) => document.querySelector<T>(of)!;
const all = (of: string) => [...document.querySelectorAll<HTMLElement>(of)];
const button = (label: string, root: ParentNode = document) => [...root.querySelectorAll("button")].find((b) => b.textContent === label || b.getAttribute("aria-label") === label)!;
const line = () => q(".f-now-head .words > p:last-of-type").textContent;
const panels = () => all(".f-panels > *").map((p) => p.getAttribute("data-task") ?? p.querySelector("form .f-id")?.textContent ?? "");
const listed = () => all("#now-cards .f-group").map((g) => `${g.dataset.side}: ${[...g.querySelectorAll<HTMLElement>(":scope > ul > .f-row")].map((r) => r.dataset.task).join(" ")}`);

beforeEach(() => {
  knowing(known("widgets"), known("gadgets"));
  setProject(P);
  openAsks.value = [];
  getNow = vi.spyOn(api.now, "getNow") as never;
  vi.spyOn(api.day, "getPick").mockResolvedValue({} as never);
  vi.spyOn(api.artifacts, "getTaskCard").mockResolvedValue({} as never);
});

afterEach(() => {
  unmountAll();
  vi.restoreAllMocks();
  drafts.value = new Map();
  openAsks.value = null;
  answeredAsks.value = [];
  asksError.value = "";
  servers.value = null;
  dashboard.value = null;
  caller.value = null;
  timelineView.set("");
  setProject("");
});

describe("the panels of Home", () => {
  it("has the oldest question and the next task, one alone, or no row at all", async () => {
    await open(day(task("FT-2", { progress: asks() }), task("FT-3"), task("FT-4"), task("FT-5", { progress: agent() })));
    openAsks.value = [ask("FT-2", 5)];
    await settled();
    expect(panels()).toEqual(["FT-2", "FT-3"]);
    expect(q(".f-askpanel .tab").textContent).toBe("An agent asks you");
    // what stands in a panel is not in the list too, and is counted all the same
    expect(listed()).toEqual(["you: FT-4", "agent: FT-5"]);
    expect(line()).toBe("3 need you, 1 is with an agent.");

    openAsks.value = [];
    answers(day(task("FT-3"), task("FT-5", { progress: agent() })));
    dayChanged.value++;
    await settled();
    expect(panels()).toEqual(["FT-3"]);

    openAsks.value = [ask("FT-3", 5)];
    await settled();
    expect(panels()).toEqual(["FT-3"]);
    expect(q(".f-next")).toBeNull();

    openAsks.value = [];
    answers(day(task("FT-5", { progress: agent() })));
    dayChanged.value++;
    await settled();
    expect(q(".f-panels")).toBeNull();
    expect(line()).toBe("Nothing needs you, 1 is with an agent.");
  });

  it("draws the oldest of several, and says how many more wait", async () => {
    await open(day(task("FT-2", { progress: asks() }), task("FT-3"), task("FT-4", { progress: asks() })));
    openAsks.value = [ask("FT-4", 9), ask("FT-9", 7), ask("FT-2", 5)];
    await settled();
    expect(panels()).toEqual(["FT-2", "FT-3"]);
    const more = q<HTMLAnchorElement>('.f-askpanel a[href="/widgets/notifications"]');
    expect(more.textContent).toBe("2 more questions wait");
    // the other asked task keeps its way to the answer, and is never the next one
    expect(q('#day-task-FT-4 [data-key="act"]').textContent).toBe("Answer");
    // and the one that is not in Now is counted
    expect(line()).toBe("4 need you.");
  });

  it("waits for the questions before it says what is next, unless they cannot be read", async () => {
    openAsks.value = null;
    await open(day(task("FT-2"), task("FT-3")));
    expect(q(".f-panels")).toBeNull();
    expect(listed()).toEqual(["you: FT-3"]);
    expect(keysNow().some((k) => k.key === "M")).toBe(false);
    asksError.value = "offline";
    await settled();
    expect(panels()).toEqual(["FT-2"]);
  });

  it("draws the next task at once for a device that may not read the questions", async () => {
    openAsks.value = null;
    await open(day(task("FT-2")), {}, [procs.now]);
    expect(panels()).toEqual(["FT-2"]);
  });

  it("edits the task that asks from its panel, with its bundle and its facts beside it", async () => {
    const members = ["FT-2", "FT-21"].map((id) => create(BundleMemberSchema, { task: ref(id), progress: you() }));
    openAsks.value = [ask("FT-21", 5)];
    await open(day(task("FT-2", { progress: asks(), members, alone: true }), task("FT-3")));
    const panel = q("#day-task-FT-2");
    expect(panel.classList.contains("f-askpanel")).toBe(true);
    expect(panel.querySelector(".f-bundle")).not.toBeNull();
    expect(panel.textContent).toContain("Deploys alone");
    q('#day-task-FT-2 [data-key="edit"]').click();
    await settled();
    expect(panel.querySelector(".f-edit")).not.toBeNull();
    // a form in a form would send both
    expect(document.querySelector("form form")).toBeNull();
  });

  it("leaves a task that is edited in its row when a question about it comes", async () => {
    await open(day(task("FT-2"), task("FT-3")));
    q('#day-task-FT-3 [data-key="edit"]').click();
    await settled();
    openAsks.value = [ask("FT-3", 5)];
    await settled();
    expect(q("#now-cards #day-task-FT-3 .f-edit")).not.toBeNull();
    expect(all("#day-task-FT-3").length).toBe(1);
    expect(q(".f-askpanel form.f-ask")).not.toBeNull();
  });
});

describe("a question that closes", () => {
  const two = () => day(task("FT-2", { progress: asks() }), task("FT-5", { progress: agent() }));

  it("leaves the panel, the line and the bell at once, before Now is read again", async () => {
    openAsks.value = [ask("FT-2", 5)];
    await open(two());
    expect([line(), asksWaiting()]).toEqual(["1 needs you, 1 is with an agent.", 1]);
    const reads = getNow.mock.calls.length;
    openAsks.value = [];
    await settled();
    expect(getNow.mock.calls.length).toBe(reads);
    expect([line(), asksWaiting()]).toEqual(["Nothing needs you, 2 are with agents.", 0]);
    expect(q(".f-panels")).toBeNull();
    expect(listed()).toEqual(["agent: FT-2 FT-5"]);
    expect(q("#day-task-FT-2").textContent).toContain("takes your answer");
  });

  it("is sent from here, and the card goes", async () => {
    openAsks.value = [ask("FT-2", 5, { questions: [create(QuestionSchema, { n: 1, text: "Merge?", options: ["merge now", "wait"] })] })];
    let left = openAsks.value;
    vi.spyOn(api.asks, "listAsks").mockImplementation((async () => ({ open: left, answered: [] })) as never);
    const answer = vi.spyOn(api.asks, "answerAsk").mockImplementation((async () => {
      left = [];
      return {};
    }) as never);
    vi.spyOn(api.runs, "getRunStatus").mockResolvedValue({ runs: [] } as never);
    await open(two());
    const key = button("Answer");
    key.focus();
    key.click();
    await settled();
    expect(answer.mock.calls[0][0]).toMatchObject({ id: "ask-FT-2-5", answers: [{ n: 1, value: "merge now" }] });
    expect(q("form.f-ask")).toBeNull();
    expect(document.activeElement).toBe(q("h1"));
  });

  it.each([
    ["another one waits", [ask("FT-5", 9)]],
    ["none waits", []],
  ])("keeps what was typed for it when it is answered elsewhere and %s", async (_, rest) => {
    openAsks.value = [ask("FT-2", 5), ...rest];
    await open(two());
    await typeIn(q<HTMLTextAreaElement>("form.f-ask textarea"), "Keep the table");
    openAsks.value = [...rest];
    await settled();
    const said = q(".f-asks > .f-notice").textContent;
    expect(said).toContain("Yours was not sent");
    expect(said).toContain("You wrote: Keep the table");
    expect(document.activeElement).toBe(rest.length > 0 ? q("form.f-ask textarea") : q("h1"));
  });

  it("is not taken for answered where the task asks again and Now is read first", async () => {
    openAsks.value = [ask("FT-2", 5)];
    await open(two());
    openAsks.value = [];
    answeredAsks.value = [ask("FT-2", 5)];
    answers(two());
    boardChanged.value++;
    await settled();
    // the new question is not read yet, and Now says already that the task asks
    expect(line()).toBe("1 needs you, 1 is with an agent.");
  });

  it("counts a question that Now does not know of yet", async () => {
    await open(day(task("FT-5", { progress: agent() })));
    expect(line()).toBe("Nothing needs you, 1 is with an agent.");
    openAsks.value = [ask("FT-5", 5)];
    await settled();
    expect(line()).toBe("1 needs you.");
    expect(panels()).toEqual(["FT-5"]);
  });

  it("keeps an answer being written while a task over the page comes and goes", async () => {
    openAsks.value = [ask("FT-2", 5)];
    await open(two());
    await typeIn(q<HTMLTextAreaElement>("form.f-ask textarea"), "Keep");
    const over = mount(<AskCards of={(a) => a.labels.task === "FT-9"} />);
    await settled();
    const { render } = await import("preact");
    render(null, over);
    await settled();
    expect(q<HTMLTextAreaElement>("form.f-ask textarea").value).toBe("Keep");
  });
});

describe("the short lists", () => {
  const up = (...ids: string[]) => ({ nextUp: ids.map((id) => create(DayCandidateSchema, { task: ref(id) })) });
  const block = (name: string) => q(`[data-block="${name}"]`);

  it("draws none that is empty", async () => {
    await open(day(task("FT-2")));
    expect(q(".f-short")).toBeNull();
    expect(all(".f-now-head nav a").map((a) => a.textContent)).toEqual(["What was finished"]);
  });

  it("starts a task and puts it into Now", async () => {
    const start = vi.spyOn(api.runs, "start").mockResolvedValue({} as never);
    const edit = vi.spyOn(api.now, "editNow").mockResolvedValue({ now: nowOf(day(task("FT-2"), task("FT-8", { progress: agent() })), up("FT-9")) } as never);
    await open(day(task("FT-2")), up("FT-8", "FT-9"));
    expect(block("candidates").querySelector(".all a")!.getAttribute("href")).toBe("/widgets/tasks");
    button("Start FT-8").click();
    await settled();
    expect(start.mock.calls[0][0]).toMatchObject({ project: P, token: "FT-8" });
    expect(edit.mock.calls[0][0]).toMatchObject({ edit: { task: "FT-8", change: { case: "added" } } });
    expect(all('[data-block="candidates"] .f-row').map((r) => r.dataset.task)).toEqual(["FT-9"]);
    expect(q(".said").textContent).toBe("FT-8 Title FT-8 is started, and it is in Now.");
    expect(listed()).toEqual(["agent: FT-8"]);
  });

  it("says under the row why a start was refused, and changes nothing", async () => {
    vi.spyOn(api.runs, "start").mockRejectedValue(new ConnectError("no agent host\nfix: open Herdr"));
    const edit = vi.spyOn(api.now, "editNow");
    await open(day(), up("FT-8"));
    button("Start FT-8").click();
    await settled();
    expect(q('[data-task="FT-8"] .under').textContent).toContain("no agent host");
    expect(button("Start FT-8").disabled).toBe(false);
    expect(edit).not.toHaveBeenCalled();
  });

  it("says that a task runs though it could not be added", async () => {
    vi.spyOn(api.runs, "start").mockResolvedValue({} as never);
    vi.spyOn(api.now, "editNow").mockRejectedValue(new ConnectError("the ledger is locked"));
    await open(day(), up("FT-8"));
    button("Start FT-8").click();
    await settled();
    expect(q(".said").textContent).toContain("is started, but it was not added to Now: the ledger is locked");
    // it is not offered again while the next read is on its way
    expect(button("Start FT-8")).toBeUndefined();
  });

  it("has no Start for a device that may not start, and only starts for one that may not change Now", async () => {
    await open(day(), up("FT-8"), [procs.now]);
    expect(button("Start FT-8")).toBeUndefined();
    unmountAll();
    vi.spyOn(api.runs, "start").mockResolvedValue({} as never);
    const edit = vi.spyOn(api.now, "editNow");
    await open(day(), up("FT-8"), [procs.now, procs.start]);
    button("Start FT-8").click();
    await settled();
    expect(edit).not.toHaveBeenCalled();
    expect(q(".said").textContent).toBe("FT-8 Title FT-8 is started.");
  });

  it("lists every app that is up, with its address once it answers", async () => {
    const run = (service: string, state: ServiceState, id?: string) => create(ServiceRunSchema, { service, state, url: `http://localhost:30${service.length}`, task: id ? ref(id) : undefined });
    servers.value = {
      project: P,
      error: "",
      res: create(ListServicesResponseSchema, {
        runs: [run("web", ServiceState.READY, "FT-2"), run("api2", ServiceState.STARTING, "FT-2"), run("gone", ServiceState.EXITED, "FT-3")],
        shared: [run("postgres", ServiceState.READY)],
        outside: [create(OutsideServerSchema, { command: "node", url: "http://localhost:5173" })],
      }),
    };
    await open(day(task("FT-2")));
    const rows = all('[data-block="apps"] .f-row').map((r) => r.textContent!.replace(/\s+/g, " ").trim());
    expect(rows).toEqual(["web FT-2localhost:303", "api2 FT-2starting", "postgres localhost:308", "node started outside f10localhost:5173"]);
    expect(block("apps").querySelector(".all a")!.getAttribute("href")).toBe("/widgets/apps");
  });

  it("lists the newest three that were finished, in place of the link at the top", async () => {
    await open(day(done("FT-11"), done("FT-12"), done("FT-13"), done("FT-14"), task("FT-2")));
    expect(all("#now-finished .f-row").map((r) => r.dataset.task)).toEqual(["FT-14", "FT-13", "FT-12"]);
    expect(block("finished").querySelector(".all a")!.getAttribute("href")).toBe("/widgets/tasks/finished");
    expect(q(".f-now-head nav")).toBeNull();
  });
});

describe("an empty Now", () => {
  const text = () => q(".f-empty").textContent;

  it("says what to do next, by what there is and what may be done", async () => {
    await open(day(), { nextUp: [create(DayCandidateSchema, { task: ref("FT-8") })] });
    expect(text()).toBe("Nothing is on the tableStart one of the tasks in Next up, or make a new one.New task");
    unmountAll();
    await open(day());
    expect(text()).toBe("Nothing is on the tablePick one from Tasks, or make a new one.New task");
    unmountAll();
    await open(day(), {}, [procs.now]);
    expect(text()).toBe("Nothing is on the table");
  });

  it("still has a question and the lists around it", async () => {
    openAsks.value = [ask("FT-9", 5)];
    await open(day(done("FT-1")));
    expect(text()).toContain("Everything on the table is finished");
    expect(line()).toBe("1 needs you.");
    expect(panels().length).toBe(1);
    expect(q("#now-finished")).not.toBeNull();
  });
});

describe("the layout and the calls of Home", () => {
  const layout = (...blocks: string[]) => {
    dashboard.value = { project: P, value: create(DashboardSchema, { pages: [create(DashboardPageSchema, { name: "now", blocks, declared: true })] }) };
  };

  it("has no timeline until it is turned on, and one where the layout names it", async () => {
    await open(day(task("FT-2"), task("FT-3")));
    expect(q(".f-line")).toBeNull();
    timelineView.set("line");
    await settled();
    // between the panels and the list
    expect(all(".f-panels, .f-line, #now-cards").map((e) => e.id || e.className)).toEqual(["f-panels", "f-line", "now-cards"]);
    unmountAll();
    timelineView.set("");
    layout("timeline", "cards");
    await open(day(done("FT-1"), task("FT-2"), task("FT-3")), { nextUp: [create(DayCandidateSchema, { task: ref("FT-8") })] });
    expect(q(".f-line")).not.toBeNull();
    // a layout from before the short lists gets none, and keeps its ways to what was finished
    expect(q(".f-short")).toBeNull();
    expect(q(".f-merged-mark").getAttribute("href")).toBe("/widgets/tasks/finished");
    expect(all(".f-now-head nav a").length).toBe(1);
  });

  it("offers no timeline where the project's layout leaves it out", async () => {
    timelineView.set("line");
    layout("cards");
    await open(day(task("FT-2"), task("FT-3")));
    expect(q(".f-line")).toBeNull();
    expect(all(".f-view legend").map((l) => l.textContent)).toEqual(["List"]);
  });

  it("asks the host once, and reads nothing else anew", async () => {
    const calls: string[] = [];
    for (const [name, client] of Object.entries(api)) {
      for (const method of Object.keys(client)) {
        if (`${name}.${method}` === "now.getNow") continue;
        vi.spyOn(client as unknown as Record<string, () => Promise<unknown>>, method).mockImplementation(async () => (calls.push(`${name}.${method}`), {}));
      }
    }
    openAsks.value = [ask("FT-2", 5)];
    await open(day(task("FT-2", { progress: asks() }), task("FT-3"), done("FT-1")), { nextUp: [create(DayCandidateSchema, { task: ref("FT-8") })] });
    expect(getNow.mock.calls.map((c: unknown[]) => c[0])).toEqual([{ project: P, check: true }]);
    expect(calls).toEqual(["day.getPick"]);
  });

  it("opens the field that adds a task by its key and by the search key, and says a refusal in it", async () => {
    await open(day(task("FT-2")));
    const pop = () => q(".f-addpop");
    expect(pop().hidden).toBe(true);
    keysNow().find((k) => k.key === "/")!.run();
    await settled();
    expect(pop().hidden).toBe(false);
    expect(document.activeElement).toBe(pop().querySelector("input"));
    const edit = vi.spyOn(api.now, "editNow").mockRejectedValueOnce(new ConnectError("no such task"));
    await typeIn(pop().querySelector("input")!, "FT-99");
    await press("Enter");
    expect(pop().hidden).toBe(false);
    expect(pop().textContent).toContain("no such task");
    edit.mockResolvedValueOnce({ now: nowOf(day(task("FT-2"), task("FT-99"))) } as never);
    await typeIn(pop().querySelector("input")!, "FT-99");
    await press("Enter");
    expect(pop().hidden).toBe(true);
    expect(document.activeElement).toBe(button("Add to Now"));
    expect(q("#day-task-FT-99")).not.toBeNull();
  });
});
