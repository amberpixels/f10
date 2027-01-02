import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { AskSchema } from "../../../gen/agents/v1/asks_pb";
import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import { EventSchema } from "../../../gen/f10/v1/events_pb";
import type { KnownProject } from "../../../gen/f10/v1/projects_pb";
import { P } from "../api";
import { settled } from "../kit/testing";
import { notifyAsk } from "../notify";
import { navigate, rename } from "../router";
import { caller } from "../session";
import {
  api, bind, hrefTo, inboxOf, inWorktree, keepProject, keyOf, nameOf, onEvent, opening, openProject, ourAsks, ours, project, projects, projectsRead, refreshProjects, rememberTitles, sameProject, setProject,
  settle, taskTitle,
} from "../store";
import { known, knowing, resolving } from "../testing";

vi.mock("../notify", async (orig) => ({ ...(await orig<typeof import("../notify")>()), notifyAsk: vi.fn(async () => {}) }));

const widgets = known("widgets");
const gadgets = known("gadgets");
const HERE = widgets.checkout;

const ask = (id: string, main: string) => create(AskSchema, { id, labels: { main, task: "FT-1" } });

/** What the daemon knows, the listed ones among it. */
let all: KnownProject[];
let resolve: ReturnType<typeof vi.spyOn>;

beforeEach(() => {
  all = [widgets, gadgets];
  caller.value = create(CallerSchema, { local: true });
  resolve = vi.spyOn(api.projects, "resolveProject").mockImplementation(resolving(() => all) as never) as never;
  vi.spyOn(api.projects, "listProjects").mockImplementation((async () => ({ projects: all })) as never);
  knowing(widgets, gadgets);
  openProject(widgets);
});

afterEach(() => {
  vi.restoreAllMocks();
  vi.mocked(notifyAsk).mockClear();
  bind(false);
  rename("/");
  setProject("");
  projects.value = [];
  projectsRead.value = "loading";
  caller.value = null;
  localStorage.clear();
  sessionStorage.clear();
});

describe("the project a tab holds", () => {
  it("is moved by an address that names another, in the tab's own storage", async () => {
    navigate("/gadgets/notifications");
    expect(project.value).toBe(gadgets.checkout);
    expect(JSON.parse(sessionStorage.getItem("f10.tab.project")!)).toMatchObject({ slug: "gadgets", checkout: gadgets.checkout });
    // a mistyped one would open every later tab
    expect(localStorage.getItem("f10.project")).toBeNull();

    // an old address has a path, a worktree's too, or an id
    navigate(`/home?root=${encodeURIComponent("/code/widgets.FT-2-slug")}`);
    expect(project.value).toBe(HERE);
    navigate(`/home?p=${encodeURIComponent(gadgets.id)}`);
    expect(opening.value.is).toBe("loading");
    await settled();
    expect(project.value).toBe(gadgets.checkout);
    navigate("/home");
    expect(project.value).toBe(gadgets.checkout);
  });

  it("is asked for where the list does not have it", async () => {
    all = [...all, known("fresh")];
    navigate("/fresh/home");
    // the page before stays the tab's until then, and none is drawn
    expect([opening.value.is, project.value]).toEqual(["loading", HERE]);
    await settled();
    expect([opening.value.is, project.value]).toEqual(["open", "/code/fresh"]);
    expect(hrefTo("/code/fresh", { page: "home" })).toBe("/fresh/home");
  });

  it("is a choice between several, and none for a name nobody has", async () => {
    all = [known("pier", "north"), known("pier", "south")];
    navigate("/pier/home");
    await settled();
    expect(opening.value).toMatchObject({ is: "which", name: "pier", choices: all });
    navigate("/quay/home");
    await settled();
    expect(opening.value).toEqual({ is: "unknown", name: "quay" });

    resolve.mockRejectedValue(new ConnectError("the daemon is restarting", Code.Unavailable));
    navigate("/quay/notifications");
    await settled();
    expect(opening.value.is).toBe("failed");
    // Back to the one that was open
    navigate("/widgets/notifications");
    expect([opening.value.is, project.value]).toEqual(["open", HERE]);
  });

  it("drops the answer to an address that was left", async () => {
    let answer = (_: unknown) => {};
    resolve.mockImplementation((() => new Promise((r) => (answer = r))) as never);
    navigate("/fresh/home");
    navigate("/gadgets/home");
    answer({ project: known("fresh") });
    await settled();
    expect(project.value).toBe(gadgets.checkout);
  });

  it("starts at the address, then the tab's, then the one last opened", async () => {
    const written = (p: KnownProject) => JSON.stringify({ id: p.id, name: p.name, slug: p.slug, checkout: p.checkout });
    const first = async () => {
      vi.resetModules();
      const s = await import("../store");
      return [s.project.value, s.opening.value.is];
    };
    localStorage.setItem("f10.project", written(widgets));
    sessionStorage.clear();
    history.replaceState(null, "", "/");
    expect(await first()).toEqual([HERE, "open"]);

    sessionStorage.setItem("f10.tab.project", written(gadgets));
    expect(await first()).toEqual([gadgets.checkout, "open"]);
    // a reload opens at once on what the tab had
    history.replaceState(null, "", "/gadgets/home");
    expect(await first()).toEqual([gadgets.checkout, "open"]);
    // another one is asked for before any page draws
    history.replaceState(null, "", "/fresh/home");
    expect((await first())[1]).toBe("loading");
    // and so is an id kept from before projects had names
    history.replaceState(null, "", "/");
    sessionStorage.setItem("f10.tab.project", widgets.id);
    expect(await first()).toEqual(["", "loading"]);
  });

  it("asks about the open one too when the page starts, because its name may be shared by now", async () => {
    navigate("/widgets/home");
    all = [known("widgets", "north"), known("widgets", "south")];
    await settle(true);
    expect(opening.value.is).toBe("which");
  });

  it("is remembered once by the tab that moved to it, not by a tab in the background", () => {
    navigate("/gadgets/home");
    keepProject(gadgets.checkout);
    expect(localStorage.getItem("f10.project")).toContain('"slug":"gadgets"');
    // another tab opens another project, and this one reads on
    localStorage.setItem("f10.project", "other");
    keepProject(gadgets.checkout);
    expect(localStorage.getItem("f10.project")).toBe("other");
  });

  it("is what was typed for a token that gets no names, at an address without it", () => {
    caller.value = create(CallerSchema, { token: "phone", procedures: [P.listAsks] });
    projects.value = [];
    setProject("");
    navigate(`/notifications?p=${encodeURIComponent("/old/widgets")}`);
    expect(project.value).toBe("/old/widgets");
    expect(resolve).not.toHaveBeenCalled();
    expect(hrefTo(project.value, { page: "notifications" })).toBe("/notifications");
    expect(hrefTo(project.value, { page: "task", task: "FT-1" })).toBeUndefined();
  });
});

describe("which project a checkout is of", () => {
  it("is asked once for a worktree whose name does not say it", async () => {
    // someone's pull request, and a task whose title was not read
    for (const tree of ["/code/widgets.fix-login", "/code/widgets.FT-12"]) {
      rememberTitles(tree, [{ id: `T${tree.length}-1`, title: "Read early" }]);
      expect(sameProject(tree, HERE)).toBe(false);
      await settled();
      expect([keyOf(tree), inWorktree(tree), ours(tree), hrefTo(tree, { page: "home" })]).toEqual([HERE, true, true, "/widgets/home"]);
      expect(taskTitle(HERE, `T${tree.length}-1`)).toBe("Read early");
    }
    expect(resolve).toHaveBeenCalledTimes(2);
    keyOf("/code/widgets.fix-login");
    keyOf("/code/widgets.FT-2-slug");
    expect(resolve).toHaveBeenCalledTimes(2);
    expect(inWorktree(HERE)).toBe(false);
  });

  it("tells two of one name apart, and two clones", async () => {
    const north = known("widgets", "north");
    knowing(widgets, north);
    rememberTitles(north.checkout, [{ id: "FT-1", title: "North's" }]);
    expect(taskTitle(HERE, "FT-1")).toBe("");
    expect(ours(north.checkout)).toBe(false);
    expect(hrefTo(north.checkout, { page: "home" })).toBe("/north-widgets/home");
    const clone = { ...widgets, checkout: "/old/widgets", slug: "acme-widgets-1a2b3c" };
    knowing(widgets, clone);
    expect(ours("/old/widgets")).toBe(false);
    expect(hrefTo("/old/widgets", { page: "home" })).toBe("/acme-widgets-1a2b3c/home");
  });

  it("is told apart on a page by its short name, only where the plain one is shared", () => {
    knowing(widgets, { ...known("widgets", "north") }, { ...known("next"), name: "Next.js", slug: "next-js" });
    expect(["/code/widgets", "/north/widgets", "/code/next", "/code/stray"].map(nameOf)).toEqual(["widgets", "north-widgets", "Next.js", "stray"]);
  });

  it("is asked again with the next list when the call failed, and no link leads there meanwhile", async () => {
    resolve.mockRejectedValueOnce(new ConnectError("restarting", Code.Unavailable));
    expect(hrefTo("/code/gadgets.pr", { page: "home" })).toBeUndefined();
    await settled();
    expect(hrefTo("/code/gadgets.pr", { page: "home" })).toBeUndefined();
    await refreshProjects();
    hrefTo("/code/gadgets.pr", { page: "home" });
    await settled();
    expect(hrefTo("/code/gadgets.pr", { page: "home" })).toBe("/gadgets/home");
  });

  it("follows a name that changes while the tab is open, a project the list does not have included", async () => {
    all = [...all, known("fresh")];
    navigate("/fresh/home");
    await settled();
    vi.mocked(api.projects.listProjects).mockImplementation((async () => ({ projects: [{ ...widgets, slug: "acme-widgets" }] })) as never);
    all = all.map((p) => ({ ...p, slug: `acme-${p.name}` }));
    await refreshProjects();
    expect(hrefTo("/code/fresh", { page: "home" })).toBe("/acme-fresh/home");
    expect(hrefTo(HERE, { page: "home" })).toBe("/acme-widgets/home");
  });
});

describe("the asks of a tab", () => {
  it("are its project's, and those no listed project claims", () => {
    const asks = [ask("a", HERE), ask("b", "/code/widgets.FT-2-slug"), ask("c", "/code/gadgets"), ask("d", "/code/renamed"), ask("e", "")];
    expect(ourAsks(asks)!.map((a) => a.id)).toEqual(["a", "b", "d", "e"]);
    expect(ourAsks(null)).toBeNull();

    // until the list is read, nothing says whose the others are
    projectsRead.value = "loading";
    expect(ourAsks(asks)!.map((a) => a.id)).toEqual(["a", "b"]);
  });

  it("notify a tab the f10 web command opened of its own project alone, and any other tab of all", async () => {
    const raise = async (id: string, main: string) => {
      onEvent(create(EventSchema, { kind: "ask_raised", payload: { case: "askRaised", value: { ask: ask(id, main) } } }));
      await settled();
    };
    const told = () => vi.mocked(notifyAsk).mock.calls.map((c) => [c[0].id, c[1]]);

    await raise("a", "/code/gadgets");
    expect(told()).toEqual([["a", "/gadgets/notifications"]]);

    bind();
    await raise("b", "/code/gadgets");
    // the name is read again first, or a tab that has the new one would not be found
    all = [{ ...widgets, slug: "acme-widgets" }, gadgets];
    await raise("c", HERE);
    expect(told().slice(1)).toEqual([["c", "/acme-widgets/notifications"]]);
  });

  it("open in the inbox that lists them", () => {
    expect(inboxOf("/code/renamed")).toBe("/widgets/notifications");
    expect(inboxOf("/code/gadgets.FT-9-x")).toBe("/gadgets/notifications");
  });
});
