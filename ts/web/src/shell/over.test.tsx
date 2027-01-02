import { create } from "@bufbuild/protobuf";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { AnswerSource, AskSchema, QuestionSchema } from "../../../gen/agents/v1/asks_pb";
import { BrowsedArtifactSchema, TaskCardSchema } from "../../../gen/f10/v1/artifacts_pb";
import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import { DayCandidateSchema } from "../../../gen/f10/v1/day_pb";
import { ExplainRunSchema, ExplainState } from "../../../gen/f10/v1/explains_pb";
import { GetRecordResponseSchema, RecordKind, RecordSchema } from "../../../gen/f10/v1/records_pb";
import { TaskSchema } from "../../../gen/f10/v1/tasks_pb";
import { Shell } from "../app";
import { mount, press, q, settled, type, unmountAll } from "../kit/testing";
import { navigate, over, rename } from "../router";
import { nowOf } from "../nowOf";
import { openedLast } from "../opened";
import { caller, token } from "../session";
import { answeredAsks, api, explainsChanged, openAsks, projects, projectsRead, setProject } from "../store";
import { known, resolving } from "../testing";
import { leaving } from "../unsent";
import { closePanel } from "./panels";
import { read } from "./reading";
import { readingWay } from "../views/Explain";

const A = "/code/widgets";
const MD = "text/markdown";
const card = (id: string, o: object = {}) =>
  create(TaskCardSchema, {
    task: { id, title: `Title of ${id}`, url: `https://github.com/acme/widgets/issues/${id.slice(3)}` },
    progress: { step: "built", mover: "person", viewer: true, move: "review it" },
    plan: { kindName: "plan", name: `${id}.md`, title: "Plan", contentType: MD },
    files: [
      { name: "Plan", file: { kindName: "plan", name: `${id}.md` } },
      { name: "Verdict", file: { kindName: "verdict", name: "1.md" } },
    ],
    verdicts: [{ verdict: "proceed", file: { kindName: "verdict", name: "1.md" } }],
    after: { id: "FT-7", title: "Title of FT-7" },
    earlierPrs: [{ number: 7, state: "merged", url: "https://github.com/acme/widgets/pull/7" }],
    ...o,
  });

const record = (kind: RecordKind, name: string, o: object = {}) =>
  create(GetRecordResponseSchema, { record: create(RecordSchema, { kind, name, subject: name === "grace" ? "The grace period" : "Autumn", task: "FT-7" }), ...o });

let files: Record<string, string>;
let runs: ReturnType<typeof create<typeof ExplainRunSchema>>[];
let audit: object;

beforeEach(() => {
  Element.prototype.scrollIntoView = vi.fn();
  readingWay.set("whole");
  caller.value = create(CallerSchema, { local: true });
  token.value = "t";
  projects.value = [known("widgets"), known("gadgets")];
  setProject(A);
  files = {};
  runs = [];
  audit = { sections: [{ title: "Bugs", blocks: [{ text: "The whole finding", finding: { title: "It leaks", state: "verified", number: "1", tasks: ["FT-7"] } }] }] };
  const never = (async function* (_: unknown, o: { signal: AbortSignal }) {
    await new Promise((r) => o.signal.addEventListener("abort", r));
  }) as never;
  vi.spyOn(api.events, "watchEvents").mockImplementation(never);
  vi.spyOn(api.events, "follow").mockResolvedValue({ sources: [] } as never);
  vi.spyOn(api.runs, "getRunStatus").mockResolvedValue({ runs: [], subtasks: [] } as never);
  vi.spyOn(api.artifacts, "getTaskCard").mockImplementation((async (r: { task: string }) => ({ card: card(r.task) })) as never);
  vi.spyOn(api.artifacts, "getArtifact").mockImplementation((async (r: { name: string }) => ({
    artifact: { name: r.name, title: `File ${r.name}`, contentType: MD },
    content: new TextEncoder().encode(files[r.name] ?? "The text of the file"),
  })) as never);
  vi.spyOn(api.tasks, "getTask").mockImplementation((async (r: { id: string }) => ({
    task: create(TaskSchema, { ref: { id: r.id, title: `Title of ${r.id}` }, state: "OPEN", text: "What the task says" }),
  })) as never);
  vi.spyOn(api.projects, "getDashboard").mockResolvedValue({} as never);
  vi.spyOn(api.projects, "listProjects").mockImplementation((async () => ({ projects: [known("widgets"), known("gadgets")] })) as never);
  vi.spyOn(api.projects, "resolveProject").mockImplementation(resolving(() => [known("widgets"), known("gadgets")]) as never);
  vi.spyOn(api.asks, "listAsks").mockResolvedValue({ open: [], answered: [] } as never);
  vi.spyOn(api.agents, "listAgents").mockResolvedValue({ agents: [] } as never);
  vi.spyOn(api.agents, "listWorkspaces").mockResolvedValue({ workspaces: [] } as never);
  vi.spyOn(api.services, "listServices").mockResolvedValue({ declared: [], runs: [], shared: [], outside: [], notes: [] } as never);
  vi.spyOn(api.now, "getNow").mockResolvedValue({ now: nowOf({}) } as never);
  vi.spyOn(api.day, "getCandidates").mockResolvedValue({
    candidates: ["FT-20", "FT-21"].map((id) => create(DayCandidateSchema, { task: { id, title: `Title of ${id}` }, why: { text: "follow-up of it", related: { id: "FT-7", title: "Title of FT-7" } } })),
    hidden: [], notes: [], more: 0,
  } as never);
  vi.spyOn(api.board, "getBoard").mockResolvedValue({} as never);
  vi.spyOn(api.explains, "listExplainRuns").mockImplementation((async (r: { run?: string }) => ({ runs: r.run ? runs.filter((x) => x.id === r.run) : runs })) as never);
  vi.spyOn(api.artifacts, "browseArtifacts").mockImplementation((async (r: { filter: string }) => {
    const name = r.filter === "audit" ? "autumn" : "grace";
    return { artifacts: [create(BrowsedArtifactSchema, { key: { kindName: r.filter, name }, label: "A file", title: name })], total: 1 };
  }) as never);
  vi.spyOn(api.artifacts, "getArtifactNotes").mockResolvedValue({ notes: [] } as never);
  vi.spyOn(api.records, "getRecord").mockImplementation((async (r: { kind: RecordKind }) =>
    r.kind === RecordKind.AUDIT ? record(r.kind, "autumn", audit) : record(r.kind, "grace", { beats: ["one", "two", "three", "four"].map((text) => ({ text })) })) as never);
});

afterEach(async () => {
  unmountAll();
  vi.restoreAllMocks();
  closePanel();
  leaving.value = "";
  over.value = "";
  openAsks.value = null;
  answeredAsks.value = [];
  projects.value = [];
  projectsRead.value = "loading";
  caller.value = null;
  token.value = null;
  rename("/");
  setProject("");
  sessionStorage.clear();
  localStorage.clear();
});

const at = () => location.pathname + location.search;
const drawer = () => q(".f-drawer");
const title = () => drawer()?.querySelector("header h2")?.textContent;
/** What the panel shows, without what it keeps out of sight. */
const shown = () => drawer()?.querySelector<HTMLElement>(".f-thing:not([hidden])");
const question = () => q("[role=alertdialog]")?.querySelector("p")?.textContent;
const link = (href: string, root: ParentNode = q(".f-main")) => [...root.querySelectorAll<HTMLAnchorElement>("a")].find((a) => a.getAttribute("href") === href)!;
const button = (text: string, root: ParentNode = document) =>
  [...root.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent === text || b.getAttribute("aria-label") === text)!;
const click = async (el: HTMLElement, o: MouseEventInit = {}) => {
  const e = new MouseEvent("click", { bubbles: true, cancelable: true, button: 0, ...o });
  el.dispatchEvent(e);
  await settled();
  return e.defaultPrevented;
};
const back = async () => {
  history.back();
  await settled();
};
async function open(to: string) {
  navigate(to);
  mount(<Shell />);
  await settled(160);
}

const TASK = "/widgets/tasks/FT-1";
const PLAN = `${TASK}/files/plan/FT-1.md`;
const SEVEN = "/widgets/tasks/FT-7";
const AUDIT = "/widgets/artifacts/audits/autumn";
const GRACE = "/widgets/artifacts/explains/grace";

describe("a document", () => {
  it("opens over its task's page, which stays, and each way to close gives the focus back to its link", async () => {
    await open(TASK);
    const page = q(".f-main").firstElementChild;
    const ways: [string, () => Promise<unknown>][] = [
      ["Escape", () => press("Escape")],
      ["Back", back],
      ["the cross", () => click(button("Close", drawer()))],
    ];
    for (const [way, close] of ways) {
      // a click alone, as Safari makes it: the link gets no focus
      (document.activeElement as HTMLElement).blur();
      await click(link(PLAN));
      expect(at(), way).toBe(`${TASK}?over=tasks/FT-1/files/plan/FT-1.md`);
      expect(title()).toBe("File FT-1.md");
      expect(q(".f-drawer-at").className).toContain("wide");
      expect(document.activeElement).toBe(q(".f-drawer header h2"));
      expect(shown()!.textContent).toContain("The text of the file");
      expect(link(PLAN, drawer()).textContent).toBe("Open full page");
      await close();
      expect(drawer(), way).toBeNull();
      expect(at()).toBe(TASK);
      expect(document.activeElement, way).toBe(link(PLAN));
      expect(q(".f-main").firstElementChild).toBe(page);
    }
  });

  it("is a page for a click with a key held, and from its own link in the panel", async () => {
    await open(TASK);
    for (const held of [{ metaKey: true }, { ctrlKey: true }, { shiftKey: true }, { button: 1 }]) {
      expect(await click(link(PLAN), held)).toBe(false);
      expect(drawer()).toBeNull();
    }
    await click(link(PLAN));
    await click(link(PLAN, drawer()));
    expect(drawer()).toBeNull();
    expect(at()).toBe(PLAN);
    expect(q(".f-main h1").textContent).toBe("File FT-1.md");
    // from the page, its task is the way back and no mention
    await click(link(TASK));
    expect(at()).toBe(TASK);
    expect(drawer()).toBeNull();
  });

  it.each([
    ["a file", PLAN, ".f-doc"],
    ["an audit", AUDIT, ".f-record > :not(header)"],
    ["an explain", GRACE, ".f-record > :not(header)"],
  ])("%s has one body on its page and in the panel", async (_, to, parts) => {
    const body = (root: Element) => [...root.querySelectorAll(parts)].map((e) => e.outerHTML.replace(/(id|for|aria-\w+|name)="[^"]*"/g, "")).join("\n");
    await open(to);
    const whole = body(q(".f-main"));
    unmountAll();
    await open(`/widgets/notifications?over=${to.slice("/widgets/".length)}`);
    expect(body(shown()!)).toBe(whole);
    expect(whole.length).toBeGreaterThan(20);
  });

  it("is up again after a reload, and closing then finds its link", async () => {
    await open(`${TASK}?over=tasks/FT-1/files/plan/FT-1.md`);
    expect(title()).toBe("File FT-1.md");
    await press("Escape");
    expect(at()).toBe(TASK);
    expect(document.activeElement).toBe(link(PLAN));
  });

  it("that no panel shows is dropped from the address", async () => {
    await open("/widgets/notifications?over=settings");
    expect(drawer()).toBeNull();
    expect(at()).toBe("/widgets/notifications");
  });

  it("of a project nobody knows says so, and another project's opens by its own name", async () => {
    await open("/widgets/notifications?over=/pier/tasks/FT-1");
    expect(shown()!.textContent).toContain("No project is called pier");
    unmountAll();
    await open("/widgets/notifications?over=/gadgets/tasks/FT-1");
    expect(api.artifacts.getTaskCard).toHaveBeenLastCalledWith({ project: "/code/gadgets", task: "FT-1" });
    expect(link("/gadgets/tasks/FT-1/files/plan/FT-1.md", drawer())).toBeDefined();
  });
});

describe("a task that is only mentioned", () => {
  it("opens in short, with nothing that changes anything", async () => {
    await open(TASK);
    const writes = [vi.spyOn(api.runs, "start"), vi.spyOn(api.runs, "forward"), vi.spyOn(api.explains, "startExplain"), vi.spyOn(api.runs, "finish")];
    const status = vi.mocked(api.runs.getRunStatus).mock.calls.length;
    await click(link(SEVEN));
    expect(at()).toBe(`${TASK}?over=tasks/FT-7`);
    expect(title()).toBe("Title of FT-7");
    const text = shown()!.textContent!;
    for (const part of ["FT-7", "You: ", "review it", "Details", "What the task says", "Files", "In GitHub"]) expect(text).toContain(part);
    expect([...shown()!.querySelectorAll("button, input, textarea, select")].map((b) => b.getAttribute("aria-label") ?? b.textContent)).toEqual(["Copy the id"]);
    for (const w of writes) expect(w).not.toHaveBeenCalled();
    // it can take many seconds for a task with no checkout
    expect(vi.mocked(api.runs.getRunStatus).mock.calls.slice(status).filter(([r]) => r.task === "FT-7")).toEqual([]);
  });

  it("is told from a row of a list", async () => {
    await open("/widgets/tasks");
    await click(link(SEVEN));
    expect(title()).toBe("Title of FT-7");
    await press("Escape");
    await click(link("/widgets/tasks/FT-20"));
    expect(drawer()).toBeNull();
    expect(at()).toBe("/widgets/tasks/FT-20");
  });

  it("opens from a text too, on a page and in the panel", async () => {
    files["FT-1.md"] = "See https://github.com/acme/widgets/issues/7 first";
    await open(PLAN);
    expect(link(SEVEN)).toBeDefined();
    await click(link(SEVEN));
    expect(title()).toBe("Title of FT-7");
    await press("Escape");
    unmountAll();
    await open(TASK);
    await click(link(PLAN));
    await click(link(SEVEN, shown()!));
    expect(title()).toBe("Title of FT-7");
    expect(document.querySelectorAll(".f-drawer").length).toBe(1);
  });

  it("whose page is up opens nothing, and closes the panel that names it", async () => {
    vi.mocked(api.asks.listAsks).mockResolvedValue({
      open: [create(AskSchema, { id: "a", labels: { main: A, task: "FT-1" }, questions: [create(QuestionSchema, { n: 1, text: "Go?", options: ["yes", "no"] })] })],
      answered: [],
    } as never);
    await open(TASK);
    const entries = history.length;
    await click(link(TASK));
    expect(drawer()).toBeNull();
    expect(history.length).toBe(entries);
    await click(link(PLAN));
    await click(link(TASK, shown()!));
    expect(drawer()).toBeNull();
    expect(at()).toBe(TASK);
  });

  it("leaves a form under it as it was, with the way back", async () => {
    vi.spyOn(api.records, "getAuditWindow").mockResolvedValue({ window: { tasks: [{ id: "FT-7", title: "Title of FT-7" }], commits: 3 } } as never);
    await open("/widgets/artifacts/audits");
    button("Run an audit").focus();
    await click(button("Run an audit"));
    const pick = q<HTMLInputElement>(".f-drawer input[type=radio]:not(:checked)");
    pick.click();
    await settled();
    read(SEVEN);
    await settled();
    expect(title()).toBe("Title of FT-7");
    expect(document.activeElement).toBe(q(".f-drawer header h2"));
    await click(button("Back to Run an audit", drawer()));
    expect(title()).toBe("Run an audit");
    expect(q(".f-drawer input[type=radio]:checked")).toBe(pick);
    await press("Escape");
    expect(drawer()).toBeNull();
    expect(document.activeElement).toBe(button("Run an audit"));
  });

  it("takes the place of an answered question, whose row gets the focus back", async () => {
    const ask = create(AskSchema, {
      id: "x", labels: { main: A, task: "FT-7" }, answeredBy: AnswerSource.API, answer: "1. wait",
      questions: [create(QuestionSchema, { n: 1, text: "Merge it?", options: ["merge", "wait"], answer: "wait" })],
    });
    vi.mocked(api.asks.listAsks).mockResolvedValue({ open: [], answered: [ask] } as never);
    vi.mocked(api.artifacts.getTaskCard).mockImplementation((async (r: { task: string }) => ({ card: card(r.task, { questions: [ask] }) })) as never);
    for (const page of ["/widgets/notifications", TASK]) {
      await open(page);
      const row = q<HTMLButtonElement>(".f-answeredrows button");
      await click(row);
      expect(title()).toBe("An answered question");
      await click(link(SEVEN, drawer()));
      expect(title()).toBe("Title of FT-7");
      expect(document.querySelectorAll(".f-drawer").length).toBe(1);
      expect(document.activeElement).toBe(q(".f-drawer header h2"));
      await back();
      expect(title()).toBe("An answered question");
      expect(document.activeElement).toBe(q(".f-drawer header h2"));
      await click(link(SEVEN, drawer()));
      await click(button("Back to the question", drawer()));
      expect(title()).toBe("An answered question");
      await back();
      expect(drawer()).toBeNull();
      await click(row);
      await click(link(SEVEN, drawer()));
      await press("Escape");
      expect(drawer()).toBeNull();
      expect(at()).toBe(page);
      expect(document.activeElement).toBe(row);
      unmountAll();
    }
  });
});

describe("the finder", () => {
  it("opens over the panel, and Back closes it first, then the panel", async () => {
    await open(TASK);
    await click(link(PLAN));
    document.activeElement!.dispatchEvent(new KeyboardEvent("keydown", { key: "k", code: "KeyK", ctrlKey: true, bubbles: true, cancelable: true }));
    await settled();
    expect(q(".f-finder")).not.toBeNull();
    await back();
    expect(q(".f-finder")).toBeNull();
    expect(title()).toBe("File FT-1.md");
    await back();
    expect(drawer()).toBeNull();
    expect(at()).toBe(TASK);
    expect(document.activeElement).toBe(link(PLAN));
  });

  it("counts a task as opened by its page, not by a mention", async () => {
    await open(TASK);
    await click(link(SEVEN));
    expect(openedLast(A).map((t) => t.id)).toEqual(["FT-1"]);
    await click(link(SEVEN, drawer()));
    expect(openedLast(A).map((t) => t.id)).toEqual(["FT-7", "FT-1"]);
  });
});

describe("going on inside the panel", () => {
  it("finds an audit as it was left, and closes from two deep to the link on the page", async () => {
    await open("/widgets/artifacts/audits");
    await click(link(AUDIT));
    const finding = shown()!.querySelector("details")!;
    finding.open = true;
    finding.dispatchEvent(new Event("toggle"));
    await settled();
    drawer().scrollTop = 340;
    drawer().dispatchEvent(new Event("scroll"));
    await click(link(SEVEN, shown()!));
    expect(title()).toBe("Title of FT-7");
    expect(button("Back to Autumn", drawer())).toBeDefined();
    expect(drawer().scrollTop).toBe(0);
    // the same task again is no step
    const entries = history.length;
    await click(link(SEVEN, drawer().querySelector(".f-thing[hidden]")!));
    expect(history.length).toBe(entries);

    await click(button("Back to Autumn", drawer()));
    expect(title()).toBe("Autumn");
    expect(shown()!.querySelector("details")).toBe(finding);
    expect(finding.open).toBe(true);
    expect(drawer().scrollTop).toBe(340);

    for (const close of [() => press("Escape"), async () => (await back(), await back())]) {
      if (!drawer()) await click(link(AUDIT));
      await click(link(SEVEN, shown()!));
      await close();
      expect(drawer()).toBeNull();
      expect(at()).toBe("/widgets/artifacts/audits");
      expect(document.activeElement).toBe(link(AUDIT));
    }
  });

  it("keeps an explain's beat and its typed question, asks only when they would go, and has its own keys", async () => {
    readingWay.set("beats");
    await open("/widgets/artifacts/explains");
    await click(link(GRACE));
    expect(shown()!.querySelectorAll(".f-beat").length).toBe(1);
    await press("Enter");
    await press("ArrowRight");
    await press("ArrowRight");
    await press("ArrowLeft");
    expect(shown()!.querySelectorAll(".f-beat").length).toBe(3);
    // none of the page's
    await press("n");
    expect(title()).toBe("The grace period");

    await click(button("Ask about this", shown()!));
    await type(shown()!.querySelector("textarea, input[type=text], .f-ask input")!, "Why?");
    await click(link(SEVEN, shown()!));
    expect(question()).toBeUndefined();
    expect(title()).toBe("Title of FT-7");
    await press("ArrowRight");
    await press("Escape");
    expect(question()).toBe("Your text is not sent. Closing loses it.");
    await click(button("Stay"));
    await back();
    expect(question()).toBeUndefined();
    expect(shown()!.querySelectorAll(".f-beat").length).toBe(3);
    await back();
    expect(question()).toBe("Your text is not sent. Closing loses it.");
    expect(title()).toBe("The grace period");
    await click(button("Close anyway"));
    expect(drawer()).toBeNull();
    expect(at()).toBe("/widgets/artifacts/explains");
  });

  it("closes the list of an @ in a question first, and keeps the question", async () => {
    vi.spyOn(api.tasks, "findTasks").mockResolvedValue({ tasks: [{ id: "FT-20", title: "Title of FT-20" }], notes: [] } as never);
    await open("/widgets/artifacts/explains");
    await click(link(GRACE));
    const box = shown()!.querySelector<HTMLInputElement>(".f-ask input, .f-ask textarea")!;
    await type(box, "Like @FT-2");
    await vi.waitFor(() => expect(q("[role=listbox]")).not.toBeNull(), { timeout: 3000 });
    await press("Escape");
    expect(q("[role=listbox]")).toBeNull();
    expect(question()).toBeUndefined();
    expect(box.value).toBe("Like @FT-2");
    await press("Escape");
    expect(question()).toBe("Your text is not sent. Closing loses it.");
  });

  it("asks nothing about what is typed on the page under it", async () => {
    await open(TASK);
    await type(q<HTMLInputElement>(".f-explain-form input"), "why?");
    await click(link(PLAN));
    await press("Escape");
    expect(question()).toBeUndefined();
    expect(q<HTMLInputElement>(".f-explain-form input").value).toBe("why?");
  });
});

describe("an explain that is started", () => {
  const run = (o: object = {}) => create(ExplainRunSchema, { id: "r1", subject: "Task FT-1", task: "FT-7", state: ExplainState.RUNNING, ...o });
  const RUN = "/widgets/artifacts/explains/run/r1";

  it("opens over the page and becomes its record there, with the focus back on its key at the end", async () => {
    runs = [run()];
    vi.spyOn(api.explains, "startExplain").mockResolvedValue({ run: run() } as never);
    await open(TASK);
    const key = button("Explain this");
    await click(key);
    expect(over.value).toBe(RUN);
    runs = [run({ state: ExplainState.DONE, record: "grace" })];
    explainsChanged.value++;
    await settled(200);
    expect(over.value).toBe(GRACE);
    expect(title()).toBe("The grace period");
    await press("Escape");
    expect(at()).toBe(TASK);
    expect(document.activeElement).toBe(key);
  });

  it("that ends out of sight takes the place of nothing", async () => {
    runs = [run()];
    await open(`/widgets/notifications?over=artifacts/explains/run/r1`);
    await click(link(SEVEN, shown()!));
    runs = [run({ state: ExplainState.DONE, record: "grace" })];
    explainsChanged.value++;
    await settled(200);
    expect(title()).toBe("Title of FT-7");
    await back();
    await settled(200);
    expect(over.value).toBe(GRACE);
  });

  it("opens nothing once the person went on to something else", async () => {
    let give = (_: unknown) => {};
    vi.spyOn(api.explains, "startExplain").mockReturnValue(new Promise((r) => (give = r)) as never);
    await open(TASK);
    await click(button("Explain this"));
    await click(link(PLAN));
    give({ run: run() });
    await settled();
    expect(title()).toBe("File FT-1.md");
  });
});

describe("the page under it", () => {
  it("keeps its search, its ticks and its rows", async () => {
    await open("/widgets/tasks");
    const search = q<HTMLInputElement>(".f-main input[type=search], .f-main .f-search input");
    await type(search, "FT-2");
    const tick = q<HTMLInputElement>(".f-candidate input[type=checkbox]");
    tick.click();
    await settled();
    await click(link(SEVEN));
    expect(title()).toBe("Title of FT-7");
    await press("Escape");
    expect(q(".f-main .f-search input, .f-main input[type=search]")).toBe(search);
    expect(search.value).toBe("FT-2");
    expect(tick.checked).toBe(true);
  });

  it("asks before a form goes for what it mentions, and gives the focus back to what opened the form", async () => {
    vi.spyOn(api.tasks, "getNewTaskDefaults").mockResolvedValue({ assignee: "", problem: "" } as never);
    vi.spyOn(api.tasks, "createTask").mockResolvedValue({ task: { id: "FT-9", title: "Made" }, printed: { stdout: "", stderr: "" } } as never);
    await open("/widgets/notifications");
    await click(button("New task"));
    const field = drawer().querySelector<HTMLInputElement>("input")!;
    await type(field, "Made");
    field.form!.requestSubmit();
    await settled();
    // the person goes on to work on it
    await click(link("/widgets/tasks/FT-9", drawer()));
    expect(at()).toBe("/widgets/tasks/FT-9");
    expect(drawer()).toBeNull();
  });
});
