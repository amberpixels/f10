import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { signal } from "@preact/signals";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { AgentSchema, WorkspaceSchema } from "../../../gen/agents/v1/agents_pb";
import { AskSchema, QuestionSchema } from "../../../gen/agents/v1/asks_pb";
import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import { DayCandidateSchema, DayTaskSchema, DayTaskState } from "../../../gen/f10/v1/day_pb";
import { FollowedSourceSchema } from "../../../gen/f10/v1/events_pb";
import { ListServicesResponseSchema, ServiceRunSchema, ServiceState } from "../../../gen/f10/v1/services_pb";
import { P } from "../api";
import { Shell } from "../app";
import { mount, press, q, settled, type, unmountAll } from "../kit/testing";
import { notifyState } from "../notify";
import { guardMoves, navigate, rename, route } from "../router";
import { nowOf } from "../nowOf";
import { caller, token } from "../session";
import { agents, api, openAsks, openProject, project, projects, projectsRead, servers, setProject, workspaces } from "../store";
import { leaving, mayLeave } from "../unsent";
import { known, resolving } from "../testing";
import { readLine } from "./KeyBar";
import { keyOf, mac } from "../chord";
import { allKeysOpen, keysNow, useKeys } from "./keys";
import { closePanel } from "./panels";
import { switcherOpen } from "./ProjectSwitcher";

/** Long enough for a busy machine, and it ends at once on a quiet one. */
const WAIT = { timeout: 4000 };
const A = "/code/widgets";
const B = "/code/gadgets";

const listed = (...dirs: string[]) => dirs.map((d) => known(d.split("/").pop()!));
const ask = (id: string, main: string) =>
  create(AskSchema, {
    id,
    agent: `claude-${id}`,
    labels: { main, task: "FT-1" },
    questions: [create(QuestionSchema, { n: 1, text: "Reuse the plan?", options: ["reuse", "re-plan"] })],
  });
const service = (service: string, state: ServiceState) => create(ServiceRunSchema, { service, state });

/** answers is what the daemon says. A test changes it before it mounts. */
let answers: { projects: string[] | Error; asks: ReturnType<typeof ask>[]; services: Record<string, ServiceState[] | Error> };

function daemon() {
  const never = (async function* (_req: unknown, opts: { signal: AbortSignal }) {
    await new Promise((r) => opts.signal.addEventListener("abort", r));
  }) as never;
  vi.spyOn(api.events, "watchEvents").mockImplementation(never);
  vi.spyOn(api.events, "follow").mockResolvedValue({ sources: [] } as never);
  vi.spyOn(api.runs, "getRunStatus").mockResolvedValue({ runs: [], subtasks: [] } as never);
  vi.spyOn(api.artifacts, "getTaskCard").mockResolvedValue({} as never);
  vi.spyOn(api.day, "getPick").mockResolvedValue({} as never);
  vi.spyOn(api.projects, "getDashboard").mockResolvedValue({} as never);
  vi.spyOn(api.projects, "listProjects").mockImplementation((async () => {
    if (answers.projects instanceof Error) throw answers.projects;
    return { projects: listed(...answers.projects) };
  }) as never);
  // a project the list does not have is found too, once it is asked for
  vi.spyOn(api.projects, "resolveProject").mockImplementation(resolving(() => [...listed(A, B), known("fresh")]) as never);
  vi.spyOn(api.asks, "listAsks").mockImplementation((async () => ({ open: answers.asks, answered: [] })) as never);
  vi.spyOn(api.agents, "listAgents").mockResolvedValue({
    agents: ["w1", "w2", "w3"].map((w) => create(AgentSchema, { name: `claude-${w}`, workspaceId: w })),
  } as never);
  vi.spyOn(api.agents, "listWorkspaces").mockResolvedValue({
    workspaces: [
      create(WorkspaceSchema, { id: "w1", label: "widgets", path: "/code/widgets" }),
      create(WorkspaceSchema, { id: "w2", label: "gadgets", path: "/code/gadgets" }),
      create(WorkspaceSchema, { id: "w3", label: "stray", path: "/code/stray" }),
    ],
  } as never);
  vi.spyOn(api.services, "listServices").mockImplementation((async (req: { project: string }) => {
    const states = answers.services[req.project] ?? [];
    if (states instanceof Error) throw states;
    return create(ListServicesResponseSchema, { shared: states.map((s, i) => service(`s${i}`, s)) });
  }) as never);
  vi.spyOn(api.now, "getNow").mockImplementation((async (req: { project: string }) => ({
    now: nowOf({
      tasks: (req.project === A ? [DayTaskState.PLANNED, DayTaskState.PLANNED, DayTaskState.FINISHED] : []).map((state) =>
        create(DayTaskSchema, { state }),
      ),
    }),
  })) as never);
  vi.spyOn(api.day, "getCandidates").mockResolvedValue({
    candidates: [create(DayCandidateSchema, {}), create(DayCandidateSchema, { removed: true })],
    hidden: [],
    notes: [],
    more: 10,
  } as never);
  vi.spyOn(api.board, "getBoard").mockResolvedValue({} as never);
}

async function open(address = "/inbox") {
  navigate(address);
  const root = mount(<Shell />);
  await settled(120);
  return root;
}

const tabsShown = () => [...document.querySelectorAll(".f-pages nav a")].map((a) => a.textContent);
const rows = () => [...document.querySelectorAll<HTMLAnchorElement>(".f-projects li a")];
const byText = (text: string, sel = "button") => [...document.querySelectorAll<HTMLElement>(sel)].find((b) => b.textContent === text)!;
const at = () => location.pathname + location.search;
const to = (path: string, p: string) => `/${p.split("/").pop()}${path}`;

beforeEach(() => {
  answers = { projects: [A, B], asks: [ask("a", "/code/widgets")], services: {} };
  caller.value = create(CallerSchema, { local: true });
  token.value = "t";
  setProject(A);
  daemon();
});

afterEach(() => {
  unmountAll();
  vi.restoreAllMocks();
  switcherOpen.value = false;
  allKeysOpen.value = false;
  closePanel();
  leaving.value = "";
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

describe("the band", () => {
  it("lists the project's pages with their numbers", async () => {
    answers.services = { [A]: [ServiceState.READY, ServiceState.EXITED] };
    answers.asks = [ask("a", "/code/widgets"), ask("b", "/code/gadgets"), ask("c", "/code/stray")];
    await open();
    expect(tabsShown()).toEqual([
      "Now2 open tasks",
      // an ask and an agent of no listed project are counted, because the page lists them
      "Inbox2 waiting for your answer",
      "Agents2 agents",
      "Candidates11 candidates",
      "Changes",
      "Records",
      "Servers1 up",
      "Settings",
    ]);
    expect(document.querySelectorAll("form.f-ask").length).toBe(2);
    expect(q(".f-pages nav a[aria-current=page]").textContent).toContain("Inbox");
  });

  it("carries no number over a switch, nor from a late answer or a failed read", async () => {
    await open();
    let answer = (_: unknown) => {};
    vi.mocked(api.now.getNow).mockImplementation((() => new Promise((r) => (answer = r))) as never);
    vi.mocked(api.day.getCandidates).mockRejectedValue(new Error("offline"));
    navigate(to("/inbox", B));
    await settled();
    expect(tabsShown().slice(0, 4)).toEqual(["Now", "Inbox", "Agents2 agents", "Candidates"]);

    navigate(to("/inbox", A));
    const late = answer;
    await settled();
    late({ now: nowOf({ tasks: [create(DayTaskSchema, { state: DayTaskState.PLANNED })] }) });
    await settled();
    // the first project's number is not taken for this one's
    expect(tabsShown()[0]).not.toContain("1 open");
  });

  it("hides what the token cannot use", async () => {
    caller.value = create(CallerSchema, { token: "phone", procedures: [P.listAsks, P.board, P.projects] });
    await open();
    expect(tabsShown().map((t) => t!.replace(/\d.*/, ""))).toEqual(["Inbox", "Changes"]);
    expect(keysNow().map((k) => k.key)).toEqual(["P", "?"]);
    expect(q(".f-pages .new")).toBeNull();
  });

  it("keeps notifications and the way out behind the live state", async () => {
    notifyState.value = "default";
    await open();
    q(".f-live").click();
    await settled();
    expect(q(".f-live").textContent).toBe("Live");
    const panel = q(".f-pages .end .f-popover");
    expect(panel.hidden).toBe(false);
    expect(panel.textContent).toContain("Signed in on this machine");
    expect(panel.textContent).toContain("Notify me");
    byText("Sign out", ".f-pages .end button").click();
    expect(token.value).toBeNull();
  });

  it("says a token that may not follow changes is not live", async () => {
    caller.value = create(CallerSchema, { token: "phone", procedures: [P.listAsks] });
    await open();
    expect(q(".f-live").textContent).toBe("Not live");
  });
});

describe("the address", () => {
  it("names the project once it is known, so Back returns to it", async () => {
    await open("/");
    expect(at()).toBe(to("/now", A));

    navigate(to("/now", B));
    await settled();
    expect(project.value).toBe(B);
    history.back();
    await settled();
    expect(project.value).toBe(A);
  });

  it("keeps what the page is shown by, and names the project on a task's page too", async () => {
    await open("/now?builtin=1#day-task-FT-1");
    expect(at() + location.hash).toBe("/widgets/now?builtin=1#day-task-FT-1");

    navigate("/task?t=FT-1");
    await settled();
    expect(at()).toBe("/widgets/tasks/FT-1");
  });
});

describe("an address of another form", () => {
  it.each([
    [`/task?p=${encodeURIComponent("/code/gadgets.FT-2-x")}&t=FT-2`, "/gadgets/tasks/FT-2"],
    ["/board?p=github.com%2Facme%2Fgadgets", "/gadgets/changes"],
    ["/project", "/widgets/candidates"],
    ["/widgets", "/widgets/now"],
    ["/widgets/nowhere", "/widgets/now"],
    ["/widgets/records", "/widgets/records/explains"],
    ["/pick?id=p1", "/pick/p1"],
  ])("%s leads to %s, and Back does not come to it again", async (old, now) => {
    await open("/widgets/inbox");
    const entries = history.length;
    navigate(old);
    await settled(120);
    expect(at()).toBe(now);
    expect(history.length).toBe(entries + 1);
    history.back();
    await settled();
    expect(at()).toBe("/widgets/inbox");
  });

  it("takes the name the project has now", async () => {
    await open("/widgets/inbox?q=1");
    projects.value = [{ ...known("widgets"), slug: "acme-widgets" }, known("widgets", "north")];
    await settled();
    expect(at()).toBe("/acme-widgets/inbox?q=1");
  });
});

describe("a name that does not say which project", () => {
  it("asks between those it fits, each a link to the same page there", async () => {
    vi.mocked(api.projects.resolveProject).mockImplementation(resolving(() => [known("pier", "north"), known("pier", "south")]) as never);
    await open("/pier/tasks/FT-1?x=1");
    expect(q(".f-main").textContent).toContain("Which pier?");
    expect([...document.querySelectorAll(".f-main a")].map((a) => a.getAttribute("href"))).toEqual(["/north-pier/tasks/FT-1?x=1", "/south-pier/tasks/FT-1?x=1"]);
    q(".f-main a").click();
    await settled(120);
    expect(project.value).toBe("/north/pier");
    expect(at()).toBe("/north-pier/tasks/FT-1?x=1");
  });

  it("says that nobody has it, and leaves the address", async () => {
    await open("/quay/now");
    expect(q(".f-main").textContent).toContain("No project is called quay");
    expect(at()).toBe("/quay/now");
  });

  it("can be tried again when it could not be asked", async () => {
    vi.mocked(api.projects.resolveProject).mockRejectedValueOnce(new Error("restarting")).mockRejectedValueOnce(new Error("restarting"));
    await open("/fresh/now");
    expect(q(".f-main").textContent).toContain("The project was not opened: restarting");
    byText("Try again").click();
    await settled(120);
    expect(project.value).toBe("/code/fresh");
  });
});

describe("a project a tab took from the last one", () => {
  it("asks when its name is shared by now, though the list has its new one first", async () => {
    openProject(known("widgets"));
    const shared = [{ ...known("widgets"), slug: "acme-widgets" }, known("widgets", "north")];
    vi.mocked(api.projects.listProjects).mockResolvedValue({ projects: shared } as never);
    vi.mocked(api.projects.resolveProject).mockImplementation((async (r: { project: string }) => {
      await new Promise((done) => setTimeout(done, 30));
      return resolving(() => shared)(r);
    }) as never);
    await open("/widgets/now");
    expect(q(".f-main").textContent).toContain("Which widgets?");
    expect(at()).toBe("/widgets/now");
  });

  it("is found again where its folder moved to, and else gives way to the first one listed", async () => {
    openProject(known("widgets"));
    const moved = { ...known("widgets"), checkout: "/new/widgets" };
    vi.mocked(api.projects.listProjects).mockResolvedValue({ projects: [known("gadgets"), moved] } as never);
    vi.mocked(api.projects.resolveProject).mockImplementation(resolving(() => [known("gadgets"), moved]) as never);
    await open("/");
    expect([project.value, at()]).toEqual(["/new/widgets", "/widgets/now"]);

    unmountAll();
    openProject(known("lost"));
    await open("/");
    expect([project.value, at()]).toEqual(["/code/gadgets", "/gadgets/now"]);
  });
});

describe("a task's page", () => {
  const back = () => [q(".f-taskhead .f-back").getAttribute("href"), q(".f-taskhead .f-back").textContent];
  const lit = () => document.querySelectorAll(".f-pages nav a[aria-current=page]").length;

  it("lights no tab, and leads back to where the person came from, after a reload too", async () => {
    await open("/widgets/candidates?q=port");
    expect(lit()).toBe(1);
    navigate("/widgets/tasks/FT-1");
    await settled();
    expect(back()).toEqual(["/widgets/candidates?q=port", "Back to Candidates"]);
    expect(lit()).toBe(0);
    expect(q(".f-tabs > button").className).toBe("");
    expect(history.state).toEqual({ from: "/widgets/candidates?q=port" });

    // its files and its demo are the same task's, so the way back stays the first one
    navigate("/widgets/tasks/FT-1/demo");
    await settled();
    expect(lit()).toBe(0);
    navigate("/widgets/tasks/FT-1");
    await settled();
    expect(back()[1]).toBe("Back to Candidates");

    navigate("/widgets/tasks/FT-2");
    await settled();
    expect(back()).toEqual(["/widgets/tasks/FT-1", "Back to FT-1"]);
  });

  it.each([
    ["/widgets/now/finished", "Back to What was finished"],
    ["/widgets/records/audits/a", "Back to Records"],
    ["/pick/p1", "Back to the standup's pick"],
  ])("names %s in the way back", async (from, label) => {
    await open(from);
    navigate("/widgets/tasks/FT-1");
    await settled();
    expect(back()).toEqual([from, label]);
  });

  it("leads to Now when it was opened directly", async () => {
    // as a new tab does: the entry says nothing of where it came from
    history.pushState(null, "", "/widgets/tasks/FT-1");
    dispatchEvent(new PopStateEvent("popstate"));
    mount(<Shell />);
    await settled(120);
    expect(back()).toEqual(["/widgets/now", "Back to Now"]);
  });

  it("keeps the way back when Back closes a panel or is refused", async () => {
    await open("/widgets/candidates");
    navigate("/widgets/tasks/FT-1");
    await settled();
    document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "n", code: "KeyN", bubbles: true, cancelable: true }));
    await settled();
    history.back();
    await settled();
    expect(q(".f-drawer")).toBeNull();
    expect([at(), ...back()]).toEqual(["/widgets/tasks/FT-1", "/widgets/candidates", "Back to Candidates"]);

    guardMoves(() => false);
    history.back();
    await settled();
    expect([at(), ...back()]).toEqual(["/widgets/tasks/FT-1", "/widgets/candidates", "Back to Candidates"]);
    expect(history.state).toEqual({ from: "/widgets/candidates" });
    guardMoves(mayLeave);
  });
});

describe("the project switcher", () => {
  it("lists each project as a link, with the asks waiting in it", async () => {
    answers.asks = [ask("a", "/code/widgets"), ask("b", "/code/gadgets"), ask("c", "/code/gadgets.FT-2-x")];
    await open("/changes");
    const key = q(".f-switch");
    expect(key.getAttribute("aria-label")).toBe("Project: widgets. Switch project. Another project needs you");
    expect(key.querySelector(".f-mark")).not.toBeNull();

    key.click();
    await settled();
    expect(rows().map((a) => [a.getAttribute("href"), a.querySelector(".f-count")?.firstChild?.textContent, a.getAttribute("aria-current")])).toEqual([
      [to("/changes", A), "1", "true"],
      [to("/changes", B), "2", null],
    ]);
    expect(q(".f-projects [role=searchbox]")).toBeNull();

    await press("Escape");
    expect(q<HTMLElement>(".f-projects").hidden).toBe(true);
    expect(document.activeElement).toBe(key);
  });

  it("marks nothing when only this project waits", async () => {
    await open();
    expect(q(".f-switch .f-mark")).toBeNull();
  });

  it("keeps the page and drops the old project's rows", async () => {
    answers.asks = [ask("a", "/code/widgets"), ask("b", "/code/gadgets")];
    await open();
    const before = q("form.f-ask");
    rows()[1].click();
    await settled();
    expect(at()).toBe(to("/inbox", B));
    expect(document.querySelectorAll("form.f-ask").length).toBe(1);
    expect(q("form.f-ask")).not.toBe(before);
  });

  it("moves on from Servers only when the new project has none", async () => {
    answers.services = { [A]: [ServiceState.READY] };
    await open(to("/servers", A));
    rows()[1].click();
    await vi.waitFor(() => expect(at()).toBe(to("/now", B)), WAIT);

    // opened by hand, the page says what the project lacks
    navigate(to("/servers", B));
    await vi.waitFor(() => expect(document.body.textContent).toContain("declares no server"), WAIT);
    expect(at()).toBe(to("/servers", B));
  });

  it("stays on Servers when the new project has some, or could not be read", async () => {
    answers.services = { [A]: [ServiceState.READY], [B]: new Error("offline") };
    await open(to("/servers", A));
    rows()[1].click();
    await vi.waitFor(() => expect(document.body.textContent).toContain("offline"), WAIT);
    expect(at()).toBe(to("/servers", B));
    rows()[0].click();
    await vi.waitFor(() => expect(at()).toBe(to("/servers", A)), WAIT);
  });

  it("searches past seven projects", async () => {
    answers.projects = [A, B, ..."cdefg".split("").map((x) => `/code/${x}`)];
    await open();
    expect(q(".f-projects [role=searchbox]")).toBeNull();
    projects.value = [...projects.value, known("pilot", "north")];
    await settled();
    await type(q<HTMLInputElement>(".f-projects [role=searchbox]"), "north");
    expect(rows().map((a) => a.querySelector("b")!.textContent)).toEqual(["north-pilot"]);
  });

  it("is only the name with one project", async () => {
    answers.projects = [A];
    await open();
    expect(q(".f-switch")).toBeNull();
    expect(q(".f-project").textContent).toBe("widgets");
    expect(keysNow().map((k) => k.key)).not.toContain("P");
  });

  it("gives a project opened by its path a row", async () => {
    await open(to("/inbox", "/code/fresh"));
    expect(rows().map((a) => a.querySelector("small")!.textContent)).toEqual(["github.com/acme/fresh", "github.com/acme/widgets", "github.com/acme/gadgets"]);
    expect(rows()[0].getAttribute("aria-current")).toBe("true");
  });

  it("has its key wherever it opens", async () => {
    answers.projects = [A];
    await open(to("/inbox", "/code/fresh"));
    expect(q(".f-switch")).not.toBeNull();
    expect(keysNow().map((k) => k.key)).toContain("P");
  });

  it("takes a typed project where none can be listed, so a wrong one is no dead end", async () => {
    answers.projects = new Error("not allowed");
    await open(to("/changes", "/code/mistyped"));
    q(".f-switch").click();
    await settled();
    await type(q<HTMLInputElement>(".f-projects .f-typed input"), "gadgets");
    q<HTMLFormElement>(".f-projects .f-typed").requestSubmit();
    await settled();
    expect(at()).toBe(to("/changes", B));
  });

  it("asks for a project when none is open or listed", async () => {
    setProject("");
    answers.projects = [];
    await open("/now");
    expect(q(".f-main").textContent).toContain("No project is open");
    await type(q<HTMLInputElement>(".f-main .f-typed input"), B);
    q<HTMLFormElement>(".f-main .f-typed").requestSubmit();
    await settled();
    expect(project.value).toBe(B);
  });
});

describe("text not sent", () => {
  it("is asked about before a switch loses an answer", async () => {
    answers.asks = [ask("a", "/code/widgets")];
    await open();
    q<HTMLInputElement>("input[value=re-plan]").click();
    await settled();
    rows()[1].click();
    await settled();
    expect(project.value).toBe(A);
    expect(q("[role=alertdialog]").textContent).toContain("not sent");
    expect(document.activeElement?.textContent).toBe("Stay");

    byText("Stay").click();
    await settled();
    expect(q("[role=alertdialog]")).toBeNull();
    expect(q<HTMLInputElement>("input[value=re-plan]").checked).toBe(true);

    rows()[1].click();
    await settled();
    byText("Leave anyway").click();
    await settled();
    expect(at()).toBe(to("/inbox", B));
    expect(q("[role=alertdialog]")).toBeNull();
  });

  it("is asked about by Back and by the band's links, and the page keeps its address", async () => {
    answers.asks = [ask("a", "/code/widgets"), ask("b", "/code/gadgets")];
    await open(to("/inbox", B));
    navigate(to("/inbox", A));
    await settled();
    q<HTMLInputElement>("input[value=re-plan]").click();
    await settled();
    history.back();
    await settled();
    expect(project.value).toBe(A);
    expect(at()).toBe(to("/inbox", A));
    expect(leaving.value).toBe(to("/inbox", B));
    expect(q<HTMLInputElement>("input[value=re-plan]").checked).toBe(true);
    byText("Stay").click();

    q(`.f-pages nav a[href="${to("/candidates", A)}"]`).click();
    await settled();
    expect(route.value.path).toBe("/widgets/inbox");
    byText("Leave anyway").click();
    await settled();
    expect(route.value.path).toBe("/widgets/candidates");
    expect(leaving.value).toBe("");
  });

  it("is nothing while an answer is at its defaults", async () => {
    await open();
    rows()[1].click();
    await settled();
    expect(project.value).toBe(B);
  });

});

describe("the address", () => {
  it("keeps a page opened before the project was written into the last one", async () => {
    navigate("/inbox");
    mount(<Shell />);
    // the frame's effects have not run yet, as on a slow device
    navigate(to("/candidates", A));
    await settled(120);
    expect(at()).toBe(to("/candidates", A));
  });
});

describe("the keys", () => {
  const press_ = async (init: KeyboardEventInit, on: Element = document.body) => {
    const e = new KeyboardEvent("keydown", { bubbles: true, cancelable: true, ...init });
    on.dispatchEvent(e);
    await settled();
    return e.defaultPrevented;
  };

  it("are buttons too, a page's own aside", async () => {
    await open();
    expect([...document.querySelectorAll(".f-keys button")].map((b) => b.textContent)).toEqual([
      "NNew task",
      "SStart tasks",
      "PProject",
      `${mac() ? "⌘K" : "Ctrl K"}Find a task`,
      "/Search",
      "?All keys",
    ]);
    byText("SStart tasks").click();
    await settled();
    expect(q(".f-drawer h2").textContent).toBe("Start tasks");
    expect(at()).toBe(to("/inbox", A));
  });

  it("open their pages and panels", async () => {
    await open();
    await press_({ key: "p", code: "KeyP" });
    expect(q<HTMLElement>(".f-projects").hidden).toBe(false);
    switcherOpen.value = false;
    await settled();

    await press_({ key: "?", code: "Slash", shiftKey: true });
    expect(q(".f-drawer").textContent).toContain("New task");
    // the panel is a list to read, so no key acts behind it
    await press_({ key: "n", code: "KeyN" });
    expect(route.value.path).toBe("/widgets/inbox");
    allKeysOpen.value = false;
    await settled();

    await press_({ key: "n", code: "KeyN" });
    expect(q(".f-drawer h2").textContent).toBe("New task");
    expect(at()).toBe(to("/inbox", A));
  });

  it("end their list with a way to the stylebook, a document of its own", async () => {
    await open();
    const load = vi.spyOn(location, "assign").mockImplementation(() => {});
    await press_({ key: "?", code: "Slash", shiftKey: true });
    q<HTMLAnchorElement>('.f-drawer a[href="/design"]').click();
    expect(load).toHaveBeenCalledWith("/design");
    expect(at()).toBe(to("/inbox", A));
  });

  it("do nothing in a field, with a modifier or on a repeat", async () => {
    await open("/candidates");
    const picker = document.createElement("select");
    q(".f-main").append(picker);
    for (const el of [q(".f-main input"), picker]) expect(await press_({ key: "n", code: "KeyN" }, el)).toBe(false);
    for (const held of ["ctrlKey", "metaKey", "altKey", "repeat"]) expect(await press_({ key: "n", code: "KeyN", [held]: true })).toBe(false);
    expect(q(".f-drawer")).toBeNull();
  });

  it("find puts the focus in the page's search, else opens the candidates' with it", async () => {
    await open();
    expect(await press_({ key: "/", code: "Slash" })).toBe(true);
    await settled();
    expect(at()).toBe(to("/candidates", A));
    expect(document.activeElement?.getAttribute("role")).toBe("searchbox");

    navigate(to("/now", A));
    await settled(120);
    await press_({ key: "/", code: "Slash" });
    expect(document.activeElement).toBe(q(".f-now-add input"));
  });

  it("are read by place on a layout with no Latin letters", () => {
    const key = (k: string, code: string) => keyOf(new KeyboardEvent("keydown", { key: k, code }));
    expect(key("\u0442", "KeyN")).toBe("N");
    expect(key("n", "KeyK")).toBe("N");
    expect(key("Enter", "Enter")).toBe("ENTER");
  });

  it("take a page's own first, and drop them when the page goes", async () => {
    await open();
    const run = vi.fn();
    const Merge = ({ label }: { label: string }) => {
      useKeys([{ key: "M", label, run: () => run(label) }]);
      return null;
    };
    const Page = () => (pageUp.value ? <Merge label={pageUp.value} /> : null);
    const pageUp = signal("Merge");
    mount(<Page />);
    pageUp.value = "Merge the next one";
    await vi.waitFor(() => expect(document.querySelector(".f-keys button")?.textContent).toBe("MMerge the next one"));
    await press_({ key: "m", code: "KeyM" });
    expect(run.mock.calls).toEqual([["Merge the next one"]]);

    // the key that only changes the look stays behind it, though it came up first
    const View = () => (useKeys([{ key: "V", label: "View", run: () => {}, last: true }]), null);
    mount(<View />);
    pageUp.value = "Merge it";
    await vi.waitFor(() => expect(keysNow().slice(0, 2).map((k) => k.label)).toEqual(["Merge it", "View"]));

    pageUp.value = "";
    await vi.waitFor(() => expect(keysNow().map((k) => k.key)).not.toContain("M"));
  });

  it("say when each source last answered", () => {
    const now = Date.now();
    const ago = (s: number) => timestampFromDate(new Date(now - s * 1000));
    const src = (name: string, o: object) => create(FollowedSourceSchema, { name, ...o });
    expect(readLine([src("host", { answeredAt: ago(70) }), src("tracker", { answeredAt: ago(2) })], now)).toBe("Host read 1 min ago, tracker read just now");
    expect(readLine([src("host", { answeredAt: ago(70), error: "offline" }), src("tracker", {})], now)).toBe("Host not read");
    expect(readLine([], now)).toBe("");
  });
});

describe("the phone's bar", () => {
  it("has three pages and More, which holds the rest and the session", async () => {
    answers.services = { [A]: [ServiceState.READY] };
    await open("/candidates");
    expect([...document.querySelectorAll(".f-tabs > nav a")].map((a) => a.textContent)).toEqual(["Now", "Inbox1 waiting for your answer", "Agents"]);
    const more = q<HTMLButtonElement>(".f-tabs > button");
    expect(more.className).toBe("on");
    more.click();
    await settled();
    const panel = q<HTMLElement>(".f-more");
    expect([...panel.querySelectorAll("a")].map((a) => a.getAttribute("href"))).toEqual(["/candidates", "/changes", "/records/explains", "/servers", "/settings"].map((p) => to(p, A)));
    expect(panel.textContent).toContain("Sign out");

    panel.querySelector("a")!.click();
    await settled();
    expect(route.value.path).toBe("/widgets/candidates");
    expect(panel.hidden).toBe(true);
  });

  it("leaves out a page the token cannot use, and keeps More", async () => {
    caller.value = create(CallerSchema, { token: "phone", procedures: [P.listAsks, P.candidates] });
    await open();
    expect([...document.querySelectorAll(".f-tabs > nav a")].length).toBe(1);
    expect(q(".f-tabs > button").textContent).toBe("More");
  });
});
