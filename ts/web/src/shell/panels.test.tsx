import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { AskSchema, QuestionSchema } from "../../../gen/agents/v1/asks_pb";
import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import { DayCandidateSchema } from "../../../gen/f10/v1/day_pb";
import { SettingsSchema } from "../../../gen/f10/v1/projects_pb";
import { StartMode } from "../../../gen/f10/v1/runs_pb";
import { P } from "../api";
import { Shell } from "../app";
import { mount, press, q, settled, type, unmountAll } from "../kit/testing";
import { navigate, rename, route } from "../router";
import { nowOf } from "../nowOf";
import { caller, token } from "../session";
import { agents, api, dayChanged, openAsks, project, projects, projectsRead, servers, setProject, workspaces } from "../store";
import { leave, leaving } from "../unsent";
import { known, resolving } from "../testing";
import { closePanel, panel, selected, useSelected } from "./panels";

const A = "/code/widgets";
const B = "/code/gadgets";

/** later is an answer the test gives when it wants to. */
function later<T>() {
  let give!: (v: T) => void;
  let refuse!: (e: unknown) => void;
  const answer = new Promise<T>((a, b) => {
    give = a;
    refuse = b;
  });
  return { answer, give, refuse };
}

let listed: () => Promise<{ projects: unknown[] }>;
let createTask: ReturnType<typeof vi.spyOn>;
let defaults: ReturnType<typeof vi.spyOn>;
let start: ReturnType<typeof vi.spyOn>;
let editNow: ReturnType<typeof vi.spyOn>;

const listing = (...dirs: string[]) => ({ projects: dirs.map((d) => known(d.split("/").pop()!)) });
const task = { id: "FT-9", title: "Name the sailing", url: "https://github.com/acme/widgets/issues/9" };
const batch = (o: object = {}) => ({ batch: 4, attached: false, task: "", branch: "", printed: { stdout: "batch 4 started\n", stderr: "" }, ...o });

beforeEach(() => {
  caller.value = create(CallerSchema, { local: true });
  token.value = "t";
  setProject(A);
  listed = async () => listing(A, B);
  const never = (async function* (_: unknown, o: { signal: AbortSignal }) {
    await new Promise((r) => o.signal.addEventListener("abort", r));
  }) as never;
  vi.spyOn(api.events, "watchEvents").mockImplementation(never);
  vi.spyOn(api.events, "follow").mockResolvedValue({ sources: [] } as never);
  vi.spyOn(api.runs, "getRunStatus").mockResolvedValue({ runs: [], subtasks: [] } as never);
  vi.spyOn(api.artifacts, "getTaskCard").mockResolvedValue({} as never);
  vi.spyOn(api.projects, "getDashboard").mockResolvedValue({} as never);
  vi.spyOn(api.projects, "listProjects").mockImplementation((() => listed()) as never);
  vi.spyOn(api.projects, "resolveProject").mockImplementation(resolving(() => [known("widgets"), known("gadgets")]) as never);
  vi.spyOn(api.asks, "listAsks").mockResolvedValue({
    open: [
      create(AskSchema, {
        id: "a",
        agent: "claude-a",
        labels: { main: "/code/widgets", task: "FT-1" },
        questions: [create(QuestionSchema, { n: 1, text: "Reuse the plan?", options: ["reuse", "re-plan"] })],
      }),
    ],
    answered: [],
  } as never);
  vi.spyOn(api.agents, "listAgents").mockResolvedValue({ agents: [] } as never);
  vi.spyOn(api.agents, "listWorkspaces").mockResolvedValue({ workspaces: [] } as never);
  vi.spyOn(api.services, "listServices").mockResolvedValue({ declared: [], runs: [], shared: [] } as never);
  vi.spyOn(api.now, "getNow").mockResolvedValue({ now: nowOf({}) } as never);
  vi.spyOn(api.day, "getCandidates").mockResolvedValue({ candidates: [], hidden: [], notes: [], more: 0 } as never);
  vi.spyOn(api.board, "getBoard").mockResolvedValue({} as never);
  createTask = vi.spyOn(api.tasks, "createTask").mockResolvedValue({ task, printed: { stdout: "FT-9\n", stderr: "" } } as never) as never;
  defaults = vi.spyOn(api.tasks, "getNewTaskDefaults").mockResolvedValue({ assignee: "", problem: "" } as never) as never;
  start = vi.spyOn(api.runs, "start").mockResolvedValue(batch() as never) as never;
  editNow = vi.spyOn(api.now, "editNow").mockResolvedValue({} as never) as never;
});

afterEach(() => {
  unmountAll();
  vi.restoreAllMocks();
  closePanel();
  leaving.value = "";
  selected.value = [];
  projects.value = [];
  projectsRead.value = "loading";
  openAsks.value = null;
  agents.value = null;
  workspaces.value = [];
  servers.value = null;
  caller.value = null;
  token.value = null;
  rename("/");
  setProject("");
  sessionStorage.clear();
  localStorage.clear();
});

const at = () => location.pathname + location.search;
const to = (path: string, p = A) => `/${p.split("/").pop()}${path}`;
const drawer = () => q<HTMLElement>(".f-drawer");
const title = () => drawer()?.querySelector("h2")?.textContent;
const question = () => q("[role=alertdialog]")?.querySelector("p")?.textContent;
const button = (text: string, root: ParentNode = document) =>
  [...root.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent === text || b.getAttribute("aria-label") === text)!;
const field = (label: string) =>
  document.getElementById([...drawer().querySelectorAll("label.name")].find((l) => l.textContent === label)!.getAttribute("for")!) as HTMLInputElement;
const said = () => [...drawer().querySelectorAll(".f-answer .f-notice")].map((n) => n.querySelector("p")!.textContent!.trim());
const click = async (text: string, root?: ParentNode) => {
  button(text, root).click();
  await settled();
};
const key = async (k: string, on: Element = document.body) => {
  on.dispatchEvent(new KeyboardEvent("keydown", { key: k, code: `Key${k.toUpperCase()}`, bubbles: true, cancelable: true }));
  await settled();
};
async function open(address = to("/inbox")) {
  navigate(address);
  const root = mount(<Shell />);
  await settled(120);
  return root;
}

describe("a panel", () => {
  it("opens over any page and leaves it as it is", async () => {
    await open();
    for (const path of ["/inbox", "/agents", "/candidates", "/changes", "/now"]) {
      navigate(to(path));
      await settled(120);
      const page = q(".f-main").firstElementChild;
      for (const [k, name] of [["n", "New task"], ["s", "Start tasks"]]) {
        await key(k);
        expect(title()).toBe(name);
        expect(at()).toBe(to(path));
        await press("Escape");
        expect(drawer()).toBeNull();
        expect(q(".f-main").firstElementChild).toBe(page);
      }
    }
  });

  it("says which project it is about", async () => {
    await open();
    await key("n");
    expect(drawer().querySelector("header p")!.textContent).toBe("In widgets. It goes to the project's tracker.");
  });

  it("gives the focus back to its button, and to More on a phone", async () => {
    await open();
    const add = q<HTMLButtonElement>(".f-pages .new");
    add.focus();
    add.click();
    await settled();
    expect(document.activeElement).toBe(field("Title"));
    await click("Close", drawer());
    expect(document.activeElement).toBe(add);

    const more = q<HTMLButtonElement>(".f-tabs > button");
    more.focus();
    more.click();
    await settled();
    await click("Start tasks", q(".f-more"));
    expect(title()).toBe("Start tasks");
    expect(q<HTMLElement>(".f-more").hidden).toBe(true);
    expect(document.activeElement).toBe(field("Tasks"));
    await press("Escape");
    expect(document.activeElement).toBe(more);
  });

  it("opens from a ticked box and a picked option, which take no letters", async () => {
    await open();
    await key("s", q("input[type=radio]"));
    expect(title()).toBe("Start tasks");
    // the same kind of option inside the panel opens nothing over it
    await key("n", q(".f-drawer input[type=radio]"));
    expect(title()).toBe("Start tasks");
    await press("Escape");
    const box = Object.assign(document.createElement("input"), { type: "checkbox" });
    q(".f-main").append(box);
    await key("n", box);
    expect(title()).toBe("New task");
  });

  it("is not offered to a token that may not, nor with no project", async () => {
    caller.value = create(CallerSchema, { procedures: [P.listAsks, P.start] });
    await open();
    await key("n");
    expect(drawer()).toBeNull();
    expect(q(".f-pages .new")).toBeNull();
    setProject("");
    await settled();
    await key("s");
    expect(drawer()).toBeNull();
  });

  it("closes on a move, and not when the page rewrites its own address", async () => {
    await open();
    await key("n");
    rename(`${to("/inbox")}?a=1`);
    await settled();
    expect(title()).toBe("New task");
    navigate(to("/agents"));
    await settled();
    expect(drawer()).toBeNull();
  });
});

describe("an old address", () => {
  it.each([["/capture", "New task"], ["/start", "Start tasks"]])("%s opens its panel over Now", async (path, name) => {
    await open("/inbox");
    navigate(path);
    await settled(120);
    expect(title()).toBe(name);
    expect(at()).toBe(to("/now"));
    // the first Back closes the panel, the second leaves the page
    history.back();
    await settled();
    expect(drawer()).toBeNull();
    expect(at()).toBe(to("/now"));
  });

  it("opens Now alone for a token that may not", async () => {
    caller.value = create(CallerSchema, { procedures: [P.now, P.listAsks] });
    await open(`/start?p=${encodeURIComponent(A)}`);
    // it reads no projects' names either, and the path does not stay in the address
    expect(at()).toBe("/now");
    expect(drawer()).toBeNull();
  });

  it("waits for a list of projects that answers late", async () => {
    setProject("");
    const list = later<{ projects: unknown[] }>();
    listed = () => list.answer;
    await open("/start");
    expect(drawer()).toBeNull();
    list.give(listing(B));
    await settled(120);
    expect(title()).toBe("Start tasks");
    expect(at()).toBe(to("/now", B));
  });

  it("waits for a project typed by hand", async () => {
    setProject("");
    listed = async () => {
      throw new Error("not allowed");
    };
    await open("/capture");
    const input = q<HTMLInputElement>(".f-main input");
    await type(input, B);
    input.form!.requestSubmit();
    await settled(120);
    expect(project.value).toBe(B);
    expect(title()).toBe("New task");
    expect(at()).toBe(to("/now", B));
  });
});

describe("closing with text not sent", () => {
  const outside = () => {
    const veil = q(".f-veil");
    for (const kind of ["pointerdown", "pointerup", "click"]) veil.dispatchEvent(new MouseEvent(kind, { bubbles: true, cancelable: true, button: 0 }));
  };

  it.each([
    ["Escape", () => press("Escape")],
    ["the cross", () => click("Close", drawer())],
    ["a press outside", async () => outside()],
  ])("asks first on %s", async (_, close) => {
    await open();
    await key("n");
    await type(field("Title"), "Refund");
    await close();
    await settled();
    expect(question()).toBe("Your text is not sent. Closing loses it.");
    expect(document.activeElement?.textContent).toBe("Stay");
    await click("Stay");
    expect(question()).toBeUndefined();
    expect(field("Title").value).toBe("Refund");
    await close();
    await settled();
    await click("Close anyway");
    expect(drawer()).toBeNull();
    // nothing is left behind to ask about
    navigate(to("/agents"));
    await settled();
    expect(leaving.value).toBe("");
  });

  it("asks also on a move within Agents, which keeps that page's own text", async () => {
    await open(to("/agents"));
    await key("n");
    await type(field("Title"), "Refund");
    leave(`${to("/agents")}?a=w1`);
    await settled();
    expect(question()).toContain("Leaving this page");
    expect(field("Title").value).toBe("Refund");
  });

  it("closes by Back alone, which keeps the page and asks the same", async () => {
    await open(to("/agents"));
    navigate(to("/inbox"));
    await settled();
    await key("n");
    history.back();
    await settled();
    expect(drawer()).toBeNull();
    expect(at()).toBe(to("/inbox"));
    await key("n");
    await type(field("Title"), "Refund");
    history.back();
    await settled();
    expect(question()).toBe("Your text is not sent. Closing loses it.");
    expect(at()).toBe(to("/inbox"));
    await click("Close anyway");
    history.back();
    await settled();
    expect(at()).toBe(to("/agents"));
  });

  it("counts a typed flow, pace or cap too, until it is sent", async () => {
    await open();
    for (const label of ["Flow", "Pace", "At once"]) {
      await key("s");
      await type(field(label), label === "At once" ? "2" : "prose");
      await press("Escape");
      expect(question(), label).toContain("Closing loses it");
      await click("Close anyway");
    }
    await key("s");
    await type(field("Tasks"), "FT-1");
    await type(field("Pace"), "fast");
    await click("Start", drawer());
    await press("Escape");
    expect(drawer()).toBeNull();
  });

  it("asks also when Escape follows the last letter at once", async () => {
    await open();
    await key("n");
    const el = field("Title");
    el.value = "R";
    el.dispatchEvent(new InputEvent("input", { bubbles: true }));
    // a render, and no time for a paint
    await Promise.resolve();
    await press("Escape");
    expect(question()).toBe("Your text is not sent. Closing loses it.");
  });

  it("takes one Escape to ask and one to stay", async () => {
    await open();
    await key("n");
    await type(field("Title"), "Refund");
    await press("Escape");
    expect(question()).toContain("Closing");
    await press("Escape");
    expect(question()).toBeUndefined();
    expect(document.activeElement).toBe(field("Title"));
    await press("Escape");
    expect(question()).toContain("Closing");
  });

  it("asks nothing for an answer on the page under it, which leaving still asks about", async () => {
    await open();
    q<HTMLInputElement>("input[value=re-plan]").click();
    await settled();
    await key("n");
    expect(title()).toBe("New task");
    await press("Escape");
    expect(drawer()).toBeNull();
    expect(q<HTMLInputElement>("input[value=re-plan]").checked).toBe(true);
    q<HTMLAnchorElement>(`.f-pages nav a[href="${to("/agents")}"]`).click();
    await settled();
    expect(question()).toContain("Leaving this page");
  });

  it("asks inside the panel when the page is left", async () => {
    await open();
    await key("s");
    await type(field("Tasks"), "FT-1");
    // as a tapped notification does
    leave(to("/agents"));
    await settled();
    expect(drawer().querySelector("[role=alertdialog]")!.textContent).toContain("Leaving this page");
    expect(document.querySelectorAll("[role=alertdialog]").length).toBe(1);
    await press("Escape");
    expect(question()).toBeUndefined();
    expect(field("Tasks").value).toBe("FT-1");
    leave(to("/agents"));
    await settled();
    await click("Leave anyway");
    expect(drawer()).toBeNull();
    expect(at()).toBe(to("/agents"));
  });
});

describe("New task", () => {
  const fill = async () => {
    await open();
    await key("n");
    await type(field("Title"), "Name the sailing");
    await type(field("What and why"), "Refund emails");
  };
  const toNow = () => drawer().querySelector<HTMLInputElement>("input[type=checkbox]")!;

  it("makes a task and shows it, with its links and what the daemon said", async () => {
    createTask.mockResolvedValue({ task, printed: { stdout: "FT-9\n", stderr: "f10: FT-9 has no kind\n" } });
    await fill();
    await click("Create task");
    expect(createTask).toHaveBeenCalledWith({ project: A, title: "Name the sailing", body: "Refund emails" });
    expect(said()).toEqual(["Created FT-9 Name the sailing", "f10: FT-9 Name the sailing has no kind"]);
    expect(q(".f-answer .f-ext").getAttribute("href")).toBe(task.url);
    expect([field("Title").value, field("What and why").value]).toEqual(["", ""]);
    expect(editNow).not.toHaveBeenCalled();
    expect(start).not.toHaveBeenCalled();

    // the link stays in the app
    q<HTMLAnchorElement>(".f-answer a[data-ref=task]").click();
    await settled();
    expect(route.value.path).toBe("/widgets/tasks/FT-9");
    expect(drawer()).toBeNull();
  });

  it("adds it to Now, then starts it", async () => {
    await fill();
    toNow().click();
    await settled();
    const before = dayChanged.value;
    await click("Create and start");
    expect(editNow.mock.calls[0][0]).toMatchObject({ project: A, edit: { task: "FT-9", change: { case: "added", value: { task: "FT-9" } } } });
    expect(dayChanged.value).toBe(before + 1);
    expect(start).toHaveBeenCalledWith({ project: A, token: "FT-9", mode: StartMode.SHIP });
    expect(editNow.mock.invocationCallOrder[0]).toBeLessThan(start.mock.invocationCallOrder[0]);
    expect(said()).toEqual(["Created FT-9 Name the sailing", "It is in Now.", "Batch 4 runs FT-9 Name the sailing"]);
    expect(toNow().checked).toBe(false);
  });

  it("keeps the text of a refused create, and says the fix", async () => {
    createTask.mockRejectedValue(new ConnectError("no tracker here\nfix: declare one", Code.FailedPrecondition));
    await fill();
    await click("Create and start");
    expect(said()).toEqual(["no tracker here declare one"]);
    expect(field("Title").value).toBe("Name the sailing");
    expect(start).not.toHaveBeenCalled();
  });

  it("tries a refused step again alone, and makes no second task", async () => {
    editNow.mockRejectedValueOnce(new ConnectError("the day is locked", Code.FailedPrecondition));
    start.mockRejectedValueOnce(new ConnectError("no agent host", Code.FailedPrecondition));
    await fill();
    toNow().click();
    await settled();
    await click("Create and start");
    expect(said()).toEqual(["Created FT-9 Name the sailing", "Not added to Now. the day is locked", "Not started. no agent host"]);
    await click("Try again");
    expect(said()[1]).toBe("It is in Now.");
    expect(start).toHaveBeenCalledTimes(1);
    await click("Try again");
    expect(said()[2]).toBe("Batch 4 runs FT-9 Name the sailing");
    expect(createTask).toHaveBeenCalledTimes(1);
  });

  it("asks for a title, and Enter in it makes the task without starting it", async () => {
    await open();
    await key("n");
    await click("Create and start");
    expect(drawer().textContent).toContain("Give the task a title.");
    expect(document.activeElement).toBe(field("Title"));
    expect(createTask).not.toHaveBeenCalled();
    await type(field("Title"), "Refund");
    field("Title").form!.requestSubmit();
    await settled();
    expect(createTask).toHaveBeenCalledTimes(1);
    expect(start).not.toHaveBeenCalled();
  });

  it("makes one task for two clicks, keeps what is typed meanwhile, and says what closing hides", async () => {
    const made = later<unknown>();
    const begun = later<unknown>();
    createTask.mockReturnValue(made.answer);
    start.mockReturnValue(begun.answer);
    await fill();
    await click("Create and start");
    await click("Creating");
    await click("Create task");
    expect(createTask).toHaveBeenCalledTimes(1);
    await type(field("Title"), "The next one");

    await press("Escape");
    expect(question()).toBe("Still working. Closing hides the answer.");
    await press("Escape");
    made.give({ task });
    await settled();
    // made, and not started yet
    expect(said()).toEqual(["Created FT-9 Name the sailing"]);
    leave(to("/agents"));
    await settled();
    expect(question()).toBe("Still working. Leaving hides the answer.");
    begun.give(batch());
    await settled();
    // the answer is there, and what is left to lose is the next task's text
    expect(question()).toBe("Your text is not sent. Leaving this page loses it.");
    await press("Escape");
    expect(said()).toContain("Batch 4 runs FT-9 Name the sailing");
    expect([field("Title").value, field("What and why").value]).toEqual(["The next one", ""]);
  });

  it("says who the task goes to, or why nobody", async () => {
    const line = () => drawer().querySelector(".f-facts")?.textContent;
    const reopen = async () => {
      closePanel();
      await settled();
      await key("n");
      await settled();
    };
    await open();
    await key("n");
    expect(defaults).toHaveBeenCalledWith({ project: A });
    expect(line()).toBeUndefined();

    defaults.mockResolvedValue({ assignee: "ann", problem: "" });
    await reopen();
    expect(line()).toBe("Assigneeann");

    defaults.mockResolvedValue({ assignee: "", problem: "gh is signed out" });
    await reopen();
    expect(line()).toBe("Assigneenobody: gh is signed out");

    // a late or a failed answer holds nothing up
    const late = later<unknown>();
    defaults.mockReturnValue(late.answer);
    await reopen();
    expect(line()).toBeUndefined();
    await type(field("Title"), "Refund");
    await click("Create task");
    expect(createTask).toHaveBeenCalledTimes(1);
    late.refuse(new ConnectError("gone", Code.Unavailable));
    await settled();
    expect(line()).toBeUndefined();
    expect(said()).toEqual(["Created FT-9 Name the sailing"]);
  });

  it("offers each step to a token that may take it", async () => {
    caller.value = create(CallerSchema, { procedures: [P.listAsks, P.createTask] });
    await open();
    await key("n");
    expect(toNow()).toBeNull();
    expect(button("Create and start")).toBeUndefined();
    expect(button("Create task")).toBeDefined();
    expect(defaults).not.toHaveBeenCalled();
  });
});

describe("Start tasks", () => {
  const begin = async (ids: string, more?: () => Promise<void>) => {
    await open();
    await key("s");
    await type(field("Tasks"), ids);
    await more?.();
    await click("Start", drawer());
  };
  const how = async (value: string) => {
    drawer().querySelector<HTMLInputElement>(`input[value=${value}]`)!.click();
    await settled();
  };

  it("sends the ids as typed, with the flow, the pace and the cap", async () => {
    await begin("FT-1,FT-2 FT-3@FT-1", async () => {
      await type(field("Flow"), "prose");
      await type(field("Pace"), "fast");
      await type(field("At once"), "2");
    });
    expect(start).toHaveBeenCalledWith({
      project: A, token: "FT-1,FT-2", tasks: ["FT-3@FT-1"], range: false, mode: StartMode.SHIP, flow: "prose", pace: "fast", parallel: 2,
    });
  });

  describe("with the project's settings", () => {
    const box = (label: string) => [...drawer().querySelectorAll(".f-field")].find((f) => f.querySelector("label")?.textContent === label)!.querySelector<HTMLButtonElement>("button.box")!;
    const options = (label: string) => [...box(label).closest(".f-field")!.querySelectorAll<HTMLElement>("[role=option]")];
    const choose = async (label: string, value: string) => {
      box(label).click();
      await settled();
      options(label).find((o) => o.dataset.value === value)!.click();
      await settled();
    };
    beforeEach(() => {
      vi.spyOn(api.projects, "getSettings").mockResolvedValue({
        settings: create(SettingsSchema, {
          flows: [
            { name: "default", steps: ["plan", "implement", "pr"], taken: ["A task that names no flow takes this one."] },
            { name: "prose", steps: ["implement", "pr"], taken: ["A task about docs takes it."] },
          ],
          paces: [{ name: "medium", default: true }, { name: "fast", changes: [{ key: "judge", value: "off" }] }],
        }),
      } as never);
    });

    it("offers its flows and paces with what each does, and leaves the default to the project", async () => {
      await begin("FT-1");
      expect(start.mock.calls[0][0]).toMatchObject({ flow: "", pace: "" });
      expect([box("Flow").textContent, box("Pace").textContent]).toEqual(["Project default", "Default, medium"]);
      box("Flow").click();
      await settled();
      expect(options("Flow").map((o) => o.querySelector("small")!.textContent)).toEqual([
        "The project's rules pick the flow", "Runs plan, implement, pr. A task that names no flow takes this one.", "Runs implement, pr. A task about docs takes it.",
      ]);
      await press("Escape");
      await choose("Flow", "prose");
      await choose("Pace", "fast");
      await click("Start", drawer());
      expect(start.mock.calls[1][0]).toMatchObject({ flow: "prose", pace: "fast" });
    });

    it("takes them from an address, a name the project has not included", async () => {
      await open("/start?flow=prose&pace=warp");
      expect(at()).toBe(to("/now"));
      expect([box("Flow").textContent, box("Pace").textContent]).toEqual(["prose", "warp"]);
      expect(drawer().querySelector<HTMLDetailsElement>(".f-fold")!.open).toBe(true);
      await type(field("Tasks"), "FT-1");
      await click("Start", drawer());
      expect(start.mock.calls[0][0]).toMatchObject({ flow: "prose", pace: "warp" });
      await press("Escape");
      // the next one opens without them
      await key("s");
      expect(box("Flow").textContent).toBe("Project default");
    });
  });

  it("reads a range and a request's address", async () => {
    await begin("FT-1 -- FT-4");
    expect(start.mock.calls[0][0]).toMatchObject({ token: "FT-1", tasks: ["FT-4"], range: true });
    expect(said()).toEqual(["Batch 4 runs FT-1 -- FT-4"]);
    await type(field("Tasks"), "https://github.com/acme/widgets/pull/7");
    expect(said()).toEqual([]);
    await click("Start", drawer());
    expect(start.mock.calls[1][0]).toMatchObject({ token: "https://github.com/acme/widgets/pull/7", tasks: [], range: false });
  });

  it("does not send what a mode refuses", async () => {
    await begin("FT-1", async () => {
      await type(field("Flow"), "prose");
      await type(field("At once"), "2");
      await how("plan");
      expect([field("Flow").disabled, field("At once").disabled]).toEqual([true, false]);
    });
    expect(start.mock.calls[0][0]).toMatchObject({ mode: StartMode.PLAN, flow: "", parallel: 2 });
    await how("discuss");
    expect([field("Flow").disabled, field("At once").disabled]).toEqual([true, true]);
    await click("Start", drawer());
    expect(start.mock.calls[1][0]).toMatchObject({ mode: StartMode.DISCUSS, flow: "", parallel: 0 });
  });

  it("names a batch's tasks as links, and a joined one's too", async () => {
    start.mockResolvedValue(batch({ attached: true, printed: { stdout: "", stderr: "f10: FT-3 is on the tracker now\n" } }));
    await begin("ft-1,ft-2 #12");
    expect(said()).toEqual(["Joined batch 4: FT-1,FT-2 #12", "f10: FT-3 is on the tracker now"]);
    expect([...drawer().querySelectorAll(".f-answer a")].map((a) => a.textContent)).toEqual(["FT-1", "FT-2", "FT-3"]);
  });

  it("names a discussion's task and branch, with the notes under its report", async () => {
    start.mockResolvedValue(batch({ batch: 0, task: "FT-1", branch: "FT-1/load", printed: { stdout: "task:    FT-1\npath:    /x\nFT-1 is closed\n", stderr: "" } }));
    await begin("FT-1");
    expect(said()).toEqual(["Started FT-1 on FT-1/load", "FT-1 is closed"]);
  });

  it("says a queued start is queued", async () => {
    start.mockResolvedValue(batch({ batch: 0 }));
    await begin("FT-1");
    expect(said()).toEqual(["Queued FT-1. It starts in a few seconds."]);
  });

  it("keeps the ids after a start, which are then not unsent", async () => {
    await begin("FT-1");
    expect(field("Tasks").value).toBe("FT-1");
    await press("Escape");
    expect(drawer()).toBeNull();
  });

  it("says a refusal with its fix, and asks for a task", async () => {
    start.mockRejectedValue(new ConnectError("no such flow\nfix: f10 flow lists them", Code.InvalidArgument));
    await begin("FT-1");
    expect(said()).toEqual(["no such flow f10 flow lists them"]);
    await type(field("Tasks"), "");
    await click("Start", drawer());
    expect(drawer().textContent).toContain("Name at least one task.");
    expect(start).toHaveBeenCalledTimes(1);
  });

  it("asks before closing or leaving hides its answer", async () => {
    const begun = later<unknown>();
    start.mockReturnValue(begun.answer);
    await begin("FT-1");
    await press("Escape");
    expect(question()).toBe("Still working. Closing hides the answer.");
    await press("Escape");
    leave(to("/agents"));
    await settled();
    expect(question()).toBe("Still working. Leaving hides the answer.");
    begun.give(batch());
    await settled();
    // the answer came, so there is nothing left to ask
    expect(question()).toBeUndefined();
    expect(said()).toEqual(["Batch 4 runs FT-1"]);
  });

  it("starts with the tasks ticked on Candidates and on the screen, in their order", async () => {
    const row = (id: string, title: string, priority = "") => create(DayCandidateSchema, { task: { id, title }, priority });
    vi.spyOn(api.day, "getCandidates").mockResolvedValue({
      candidates: [row("FT-1", "Load the board", "high"), row("FT-2", "Tidy the repairs"), row("FT-3", "Rename the flag", "high")],
      hidden: [],
      notes: [],
      more: 0,
    } as never);
    await open(to("/candidates"));
    const box = (id: string) => q<HTMLInputElement>(`[data-task="${id}"] input[type=checkbox]`);
    for (const id of ["FT-3", "FT-2"]) {
      box(id).click();
      await settled();
    }
    box("FT-1").click();
    // a render, and no time for a paint
    await Promise.resolve();
    // the focus is still on the box, as after a click
    await key("s", box("FT-1"));
    expect(field("Tasks").value).toBe("FT-1 FT-2 FT-3");
    await press("Escape");
    expect(drawer()).toBeNull();

    // a filter hides one: it stays ticked and is not started
    await click("High priority", q(".f-main"));
    await vi.waitFor(() => expect(box("FT-2")).toBeNull(), 3000);
    await key("s");
    expect(field("Tasks").value).toBe("FT-1 FT-3");
    await press("Escape");

    navigate(to("/inbox"));
    await settled(120);
    await key("s");
    expect(field("Tasks").value).toBe("");
  });

  it("starts with the tasks selected on the page, which are not unsent", async () => {
    await open();
    const Page = () => {
      useSelected(["FT-2", "FT-1"]);
      return null;
    };
    const page = mount(<Page />);
    await settled();
    await key("s");
    expect(field("Tasks").value).toBe("FT-2 FT-1");
    await press("Escape");
    expect(panel.value).toBe("");
    // another page has none of them
    page.remove();
    unmountAll();
    await settled();
    expect(selected.value).toEqual([]);
  });
});
