import { create } from "@bufbuild/protobuf";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { AskSchema } from "../../../gen/agents/v1/asks_pb";
import { EventSchema } from "../../../gen/f10/v1/events_pb";
import { KnownProjectSchema } from "../../../gen/f10/v1/projects_pb";
import { notifyAsk } from "../notify";
import { navigate, rename } from "../router";
import { bind, inboxOf, keepProject, onEvent, ourAsks, project, projects, projectsRead, setProject } from "../store";

vi.mock("../notify", async (orig) => ({ ...(await orig<typeof import("../notify")>()), notifyAsk: vi.fn(async () => {}) }));

const ID = "github.com/acme/widgets";
const OTHER = "github.com/acme/gadgets";
const HERE = "/code/widgets";

const ask = (id: string, main: string) => create(AskSchema, { id, labels: { main, task: "FT-1" } });

beforeEach(() => {
  projects.value = [ID, OTHER].map((id) => create(KnownProjectSchema, { id, name: id.split("/").pop() }));
  projectsRead.value = "ok";
  setProject(ID);
});

afterEach(() => {
  vi.mocked(notifyAsk).mockClear();
  projects.value = [];
  projectsRead.value = "loading";
  bind(false);
  rename("/");
  setProject("");
  localStorage.clear();
});

describe("the project a tab holds", () => {
  it("is moved by an address that names another, in the tab's own storage", () => {
    navigate(`/inbox?p=${encodeURIComponent(OTHER)}`);
    expect(project.value).toBe(OTHER);
    expect(sessionStorage.getItem("f10.tab.project")).toBe(OTHER);
    // a mistyped one would open every later tab
    expect(localStorage.getItem("f10.project")).toBeNull();

    navigate(`/day?root=${encodeURIComponent("/code/widgets.FT-2-slug")}`);
    expect(project.value).toBe(HERE);
    navigate("/day");
    expect(project.value).toBe(HERE);
  });

  it("stays as it is for the same project under its other name", () => {
    navigate(`/task?p=${encodeURIComponent(HERE)}&t=FT-1`);
    expect(project.value).toBe(ID);
  });

  it("starts at the address, then the tab's, then the one last opened", async () => {
    const first = async () => {
      vi.resetModules();
      return (await import("../store")).project.value;
    };
    localStorage.setItem("f10.project", "last");
    sessionStorage.removeItem("f10.tab.project");
    history.replaceState(null, "", "/");
    expect(await first()).toBe("last");

    // another tab opening another project changes nothing here
    localStorage.setItem("f10.project", "elsewhere");
    expect(await first()).toBe("last");

    history.replaceState(null, "", "/day?p=named");
    expect(await first()).toBe("named");
  });

  it("is a worktree's main checkout, on a first load too", async () => {
    vi.resetModules();
    history.replaceState(null, "", `/task?p=${encodeURIComponent("/code/widgets.FT-2-x")}&t=FT-2`);
    expect((await import("../store")).project.value).toBe(HERE);
    expect(sessionStorage.getItem("f10.tab.project")).toBe(HERE);
  });

  it("is remembered once by the tab that moved to it, not by a tab in the background", () => {
    keepProject(ID);
    expect(localStorage.getItem("f10.project")).toBe(ID);
    // another tab opens another project, and this one reads on
    localStorage.setItem("f10.project", OTHER);
    keepProject(ID);
    expect(localStorage.getItem("f10.project")).toBe(OTHER);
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

  it("notify a tab the dashboard command opened of its own project alone, and any other tab of all", () => {
    const raise = (id: string, main: string) =>
      onEvent(create(EventSchema, { kind: "ask_raised", payload: { case: "askRaised", value: { ask: ask(id, main) } } }));
    const told = () => vi.mocked(notifyAsk).mock.calls.map((c) => [c[0].id, c[1]]);

    raise("a", "/code/gadgets");
    expect(told()).toEqual([["a", `/inbox?p=${encodeURIComponent(OTHER)}`]]);

    bind();
    raise("b", "/code/gadgets");
    raise("c", HERE);
    expect(told().slice(1)).toEqual([["c", `/inbox?p=${encodeURIComponent(ID)}`]]);
  });

  it("open in the inbox that lists them", () => {
    expect(inboxOf("/code/renamed")).toBe(`/inbox?p=${encodeURIComponent(ID)}`);
    expect(inboxOf("/code/gadgets.FT-9-x")).toBe(`/inbox?p=${encodeURIComponent(OTHER)}`);
  });
});
