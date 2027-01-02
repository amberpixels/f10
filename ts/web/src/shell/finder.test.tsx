import { create } from "@bufbuild/protobuf";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { TaskCardSchema } from "../../../gen/f10/v1/artifacts_pb";
import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import { P } from "../api";
import { Shell } from "../app";
import { marked, mount, press, q, settled, type, unmountAll } from "../kit/testing";
import { nowOf } from "../nowOf";
import { openedLast } from "../opened";
import { navigate, rename } from "../router";
import { caller, token } from "../session";
import { agents, api, openAsks, projects, projectsRead, setProject } from "../store";
import { known, resolving } from "../testing";
import { leaving } from "../unsent";
import { closeFinder, finderOpen } from "./finder";
import { keysNow } from "./keys";
import { closePanel, panel } from "./panels";

const A = "/code/widgets";
const WAIT = { timeout: 4000 };
const ref = (id: string, title: string) => ({ id, title, url: "", apiUrl: "" });
type Reply = { tasks?: ReturnType<typeof ref>[]; unread?: string } | Error | Promise<unknown>;

/** What this machine and the tracker answer, by the text. */
let local: Record<string, Reply>;
let tracker: Record<string, Reply>;
let find: ReturnType<typeof vi.spyOn>;
let platform: ReturnType<typeof vi.spyOn>;

beforeEach(() => {
  local = {};
  tracker = {};
  caller.value = create(CallerSchema, { local: true });
  token.value = "t";
  setProject(A);
  platform = vi.spyOn(navigator, "platform", "get").mockReturnValue("MacIntel");
  const never = (async function* (_: unknown, o: { signal: AbortSignal }) {
    await new Promise((r) => o.signal.addEventListener("abort", r));
  }) as never;
  vi.spyOn(api.events, "watchEvents").mockImplementation(never);
  vi.spyOn(api.events, "follow").mockResolvedValue({ sources: [] } as never);
  vi.spyOn(api.runs, "getRunStatus").mockResolvedValue({ runs: [], subtasks: [] } as never);
  vi.spyOn(api.artifacts, "getTaskCard").mockImplementation((async ({ task }: { task: string }) => ({
    // an id nobody has comes back with no title
    card: create(TaskCardSchema, { task: ref(task, task === "FT-404" ? "" : `Title of ${task}`) }),
  })) as never);
  vi.spyOn(api.tasks, "getTask").mockResolvedValue({} as never);
  vi.spyOn(api.projects, "getDashboard").mockResolvedValue({} as never);
  vi.spyOn(api.projects, "listProjects").mockResolvedValue({ projects: [known("widgets"), known("gadgets")] } as never);
  vi.spyOn(api.projects, "resolveProject").mockImplementation(resolving(() => [known("widgets"), known("gadgets")]) as never);
  vi.spyOn(api.asks, "listAsks").mockResolvedValue({ open: [], answered: [] } as never);
  vi.spyOn(api.agents, "listAgents").mockResolvedValue({ agents: [] } as never);
  vi.spyOn(api.agents, "listWorkspaces").mockResolvedValue({ workspaces: [] } as never);
  vi.spyOn(api.services, "listServices").mockResolvedValue({ declared: [], runs: [], shared: [], outside: [] } as never);
  vi.spyOn(api.now, "getNow").mockResolvedValue({ now: nowOf({}) } as never);
  vi.spyOn(api.day, "getCandidates").mockResolvedValue({ candidates: [], hidden: [], notes: [], more: 0 } as never);
  vi.spyOn(api.board, "getBoard").mockResolvedValue({} as never);
  find = vi.spyOn(api.tasks, "findTasks").mockImplementation((async (r: { query: string; tracker?: boolean }) => {
    const got = await ((r.tracker ? tracker : local)[r.query] ?? {});
    if (got instanceof Error) throw got;
    return { tasks: [], unread: "", tracker: "GitHub", ...(got as object) };
  }) as never) as never;
});

afterEach(() => {
  unmountAll();
  vi.restoreAllMocks();
  closeFinder();
  closePanel();
  leaving.value = "";
  projects.value = [];
  projectsRead.value = "loading";
  openAsks.value = null;
  agents.value = null;
  caller.value = null;
  token.value = null;
  rename("/");
  setProject("");
  sessionStorage.clear();
  localStorage.clear();
});

const at = () => location.pathname;
const box = () => q(".f-finder");
const field = () => q<HTMLInputElement>(".f-finder input");
const rows = () => [...document.querySelectorAll(".f-finder .opt")].map((r) => r.textContent);
const note = () => q(".f-finder .none").textContent;
/** The texts asked for, those for the tracker with a star. */
const asked = () => find.mock.calls.map(([r]: unknown[]) => (r as { query: string; tracker?: boolean }).query + ((r as { tracker?: boolean }).tracker ? "*" : ""));

async function chord(o: KeyboardEventInit = { metaKey: true }, on: Element = document.activeElement ?? document.body) {
  const e = new KeyboardEvent("keydown", { key: "k", code: "KeyK", bubbles: true, cancelable: true, ...o });
  on.dispatchEvent(e);
  await settled();
  return e.defaultPrevented;
}
async function open(page = "/widgets/notifications") {
  navigate(page);
  mount(<Shell />);
  await settled(120);
}
/** put is a text pasted whole, with no wait after it. */
function put(text: string) {
  field().value = text;
  field().dispatchEvent(new InputEvent("input", { bubbles: true }));
}
const drawn = (want: (string | null)[]) => vi.waitFor(() => expect(rows()).toEqual(want), WAIT);
const byText = (text: string) => [...document.querySelectorAll<HTMLElement>("button")].find((b) => b.textContent === text)!;

describe("opening the finder", () => {
  it("works on every page by the keyboard alone, and the second press closes it", async () => {
    await open();
    for (const page of ["home", "notifications", "agents", "tasks", "changes", "settings", "artifacts/explains", "artifacts/audits", "tasks/FT-1", "tasks/FT-1/demo", "tasks/finished"]) {
      navigate(`/widgets/${page}`);
      await settled();
      expect(await chord(), page).toBe(true);
      expect(document.activeElement, page).toBe(field());
      await chord();
      expect(box(), page).toBeNull();
    }
  });

  it("works from a field and over a panel, whose text stays", async () => {
    await open();
    await press("n");
    expect(panel.value).toBe("new");
    const title = q<HTMLInputElement>(".f-drawer input");
    await type(title, "Half a title");
    await chord();
    expect(document.activeElement).toBe(field());
    await press("Escape");
    expect(box()).toBeNull();
    expect(panel.value).toBe("new");
    expect(title.value).toBe("Half a title");
    expect(document.activeElement).toBe(title);
  });

  it("asks before a pick loses text, and stays shut while it asks", async () => {
    local.one = { tasks: [ref("FT-1", "One")] };
    await open();
    await press("n");
    await type(q<HTMLInputElement>(".f-drawer input"), "Half a title");
    await chord();
    put("one");
    await drawn(["FT-1One", "Search GitHub too"]);
    await press("Enter");
    expect(box()).toBeNull();
    expect(q(".f-drawer [role=alertdialog]").textContent).toContain("not sent");
    expect(at()).toBe("/widgets/notifications");
    await chord();
    expect(finderOpen.value).toBe(false);
    byText("Leave anyway").click();
    await settled();
    expect(at()).toBe("/widgets/tasks/FT-1");
  });

  it("leaves a Mac's Ctrl+K to a text field, and takes it anywhere else", async () => {
    await open();
    await press("n");
    expect(await chord({ ctrlKey: true }, q(".f-drawer input"))).toBe(false);
    expect(finderOpen.value).toBe(false);
    platform.mockReturnValue("Linux x86_64");
    expect(await chord({ ctrlKey: true }, q(".f-drawer input"))).toBe(true);
    expect(finderOpen.value).toBe(true);
  });

  it("goes by the key's place on another layout, and K alone does nothing", async () => {
    await open();
    await press("k");
    expect(finderOpen.value).toBe(false);
    await chord({ metaKey: true, key: "л" });
    expect(finderOpen.value).toBe(true);
  });

  it("is at the top on a phone too, and Back closes it before a panel", async () => {
    await open();
    const key = q<HTMLButtonElement>(".f-top .find");
    key.focus();
    key.click();
    await settled();
    expect(document.activeElement).toBe(field());
    q<HTMLButtonElement>(".f-finder [aria-label=Close]").click();
    await settled();
    expect(document.activeElement).toBe(key);
    await press("n");
    await chord();
    dispatchEvent(new PopStateEvent("popstate"));
    await settled();
    expect(box()).toBeNull();
    expect(panel.value).toBe("new");
    dispatchEvent(new PopStateEvent("popstate"));
    await settled();
    expect(panel.value).toBe("");
  });

  it("is not there for a token that may not search", async () => {
    caller.value = create(CallerSchema, { token: "phone", procedures: [P.listAsks, P.projects, P.resolve, P.card] });
    await open("/widgets/tasks/FT-1");
    expect(keysNow().map((k) => k.label)).not.toContain("Find a task");
    expect(byText("Find a task")).toBeUndefined();
    expect(await chord()).toBe(false);
    expect(box()).toBeNull();
    expect(openedLast(A)).toEqual([]);
  });
});

describe("what the finder asks", () => {
  it("asks no tracker while something here matches, until it is told to", async () => {
    local.panel = { tasks: [ref("FT-1", "Side panel")] };
    tracker.panel = { tasks: [ref("FT-1", "Side panel"), ref("FT-70", "Another panel")] };
    await open();
    await chord();
    put("panel");
    await drawn(["FT-1Side panel", "Search GitHub too"]);
    await new Promise((r) => setTimeout(r, 900));
    expect(asked()).toEqual(["panel"]);
    await press("ArrowDown");
    await press("Enter");
    await drawn(["FT-1Side panel", "FT-70Another panel"]);
    expect(asked()).toEqual(["panel", "panel*"]);
    // the mark goes to the first thing the tracker brought
    expect(marked()).toContain("FT-70");
    await press("Enter");
    expect(at()).toBe("/widgets/tasks/FT-70");
  });

  it("asks it once by itself when nothing matches, and says when it has nothing", async () => {
    await open();
    await chord();
    put("zeppelin");
    await vi.waitFor(() => expect(note()).toBe("No open task in GitHub matches. A closed one opens by its id."), WAIT);
    put("zeppeli");
    await vi.waitFor(() => expect(asked()).toEqual(["zeppelin", "zeppelin*", "zeppeli", "zeppeli*"]), WAIT);
    put("zeppelin");
    await settled(900);
    expect(asked().length).toBe(4);
  });

  it("asks nothing by itself for one letter", async () => {
    await open();
    await chord();
    put("z");
    await drawn(["Search GitHub"]);
    await new Promise((r) => setTimeout(r, 800));
    expect(asked()).toEqual(["z"]);
  });

  it("reads a full id never read before", async () => {
    local["FT-99"] = { unread: "FT-99" };
    tracker["FT-99"] = { tasks: [ref("FT-99", "Ninety nine")] };
    await open();
    await chord();
    put("FT-99");
    await drawn(["FT-99Ninety nine"]);
    expect(asked()).toEqual(["FT-99", "FT-99*"]);
    await press("Enter");
    expect(at()).toBe("/widgets/tasks/FT-99");
  });

  it("never opens FT-990 for FT-99", async () => {
    local["FT-99"] = { unread: "FT-99", tasks: [ref("FT-990", "Longer")] };
    let answer = (_: unknown) => {};
    tracker["FT-99"] = new Promise((r) => (answer = r));
    await open();
    await chord();
    put("FT-99");
    await drawn(["Read FT-99 from GitHub", "FT-990Longer"]);
    await press("Enter");
    await drawn(["Reading FT-99 from GitHub…", "FT-990Longer"]);
    await press("Enter");
    expect(at()).toBe("/widgets/notifications");
    answer({ tasks: [ref("FT-990", "Longer")] });
    await drawn(["No task FT-99 in GitHub", "FT-990Longer"]);
    await press("Enter");
    expect(at()).toBe("/widgets/notifications");
  });

  it("keeps what matches here when the tracker fails, and tries again when told", async () => {
    local.panel = { tasks: [ref("FT-1", "Side panel")] };
    tracker.panel = new Error("rate limited");
    await open();
    await chord();
    put("panel");
    await drawn(["FT-1Side panel", "Search GitHub too"]);
    await press("ArrowUp");
    await press("Enter");
    await drawn(["FT-1Side panel", "Search GitHub again"]);
    expect(note()).toContain("Could not ask GitHub: rate limited");
    tracker.panel = { tasks: [ref("FT-1", "Side panel")] };
    await press("Enter");
    await drawn(["FT-1Side panel"]);
  });

  it("says of another repository's address nothing about the task here", async () => {
    const link = "https://github.com/other/repo/issues/12";
    local[link] = { unread: "FT-12" };
    await open();
    await chord();
    put(link);
    await drawn(["This address is no task of this project"]);
  });

  it("offers to search again when this machine could not be searched", async () => {
    local.panel = new Error("offline");
    await open();
    await chord();
    put("panel");
    await drawn(["Search again"]);
    expect(note()).toBe("The tasks were not searched: offline");
    local.panel = { tasks: [ref("FT-1", "Side panel")] };
    await press("Enter");
    await drawn(["FT-1Side panel", "Search GitHub too"]);
    expect(asked()).toEqual(["panel", "panel"]);
  });

  it("drops an answer to a text that has changed", async () => {
    let answer = (_: unknown) => {};
    local.old = new Promise((r) => (answer = r));
    local.new = { tasks: [ref("FT-2", "New")] };
    await open();
    await chord();
    put("old");
    await vi.waitFor(() => expect(asked()).toEqual(["old"]), WAIT);
    put("new");
    await drawn(["FT-2New", "Search GitHub too"]);
    answer({ tasks: [ref("FT-1", "Old")] });
    await settled();
    expect(rows()[0]).toBe("FT-2New");
  });

  it("holds an early Enter for the text it was pressed on", async () => {
    local.one = { tasks: [ref("FT-1", "One")] };
    local["one two"] = { tasks: [ref("FT-12", "One two")] };
    await open();
    await chord();
    put("one");
    await drawn(["FT-1One", "Search GitHub too"]);
    put("one two");
    await settled(20);
    await press("Enter");
    await vi.waitFor(() => expect(at()).toBe("/widgets/tasks/FT-12"), WAIT);
  });
});

describe("the tasks opened last", () => {
  it("are listed for an empty text, without the one that is up and those of another project", async () => {
    await open("/widgets/tasks/FT-1");
    for (const page of ["/widgets/tasks/FT-404", "/gadgets/tasks/FT-7", "/widgets/tasks/FT-2", "/widgets/tasks/FT-3"]) {
      navigate(page);
      await settled(120);
    }
    await chord();
    expect(q(".f-finder .head").textContent).toBe("Opened last");
    expect(rows()).toEqual(["FT-2Title of FT-2", "FT-1Title of FT-1"]);
    expect(asked()).toEqual([]);
    await press("Enter");
    expect(at()).toBe("/widgets/tasks/FT-2");
    await settled(120);
    expect(openedLast(A).map((t) => t.id)).toEqual(["FT-2", "FT-3", "FT-1"]);
  });

  it("are forgotten on sign-out", async () => {
    await open("/widgets/tasks/FT-1");
    expect(openedLast(A).length).toBe(1);
    byText("Sign out").click();
    expect(openedLast(A)).toEqual([]);
  });
});
