import { afterEach, beforeAll, describe, expect, it, vi } from "vitest";

import { mount, settled, unmountAll } from "../kit/testing";
import { keepApart, route } from "../router";
import { agents, agentsError, answeredAsks, asksError, openAsks, projects, projectsRead, runs, servers, sources, workspaces } from "../store";
import { samples } from "./daemon";
import { find } from "./pages";

/** The address and the history of the browser, which no sample may move. */
let before: string;
beforeAll(() => {
  before = location.href;
});

/** open draws a screen's sample as its frame does. */
async function open(slug: string, name: string) {
  const sample = find(`screens/${slug}`)!.samples!.find((x) => x.name === name)!;
  samples(sample.mood);
  keepApart(sample.at!);
  const Draw = sample.draw;
  mount(<Draw />);
  await settled(20);
  if (sample.mood !== "loading") await vi.waitFor(() => expect(document.querySelector(".f-main .f-skel")).toBeNull(), 5000);
  await settled(20);
}

afterEach(() => {
  unmountAll();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  for (const x of [openAsks, agents, runs, servers]) x.value = null;
  for (const x of [asksError, agentsError]) x.value = "";
  answeredAsks.value = [];
  projects.value = [];
  workspaces.value = [];
  sources.value = [];
  projectsRead.value = "loading";
});

const text = () => document.querySelector(".f-main")!.textContent!;
const button = (name: string) => [...document.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent!.trim() === name || b.getAttribute("aria-label") === name)!;

const PAGES = ["now", "finished", "candidates", "agents", "inbox", "servers", "explains", "audits", "standup"];

describe("a screen", () => {
  it("asks which project a shared name means, and says that nobody has one", async () => {
    await open("opening", "A name that several have");
    expect(text()).toContain("Which pier?");
    unmountAll();
    await open("opening", "A name nobody has");
    expect(text()).toContain("No project is called quay");
  });

  it.each(PAGES)("%s says that it is loading, under its title", async (slug) => {
    await open(slug, "Loading");
    expect(document.querySelector("h1")!.textContent).not.toBe("");
    expect(text()).toContain("Loading");
  });

  it.each(PAGES.filter((p) => p !== "now" && p !== "candidates"))("%s has an EmptyState with nothing in it", async (slug) => {
    await open(slug, "Empty");
    expect(document.querySelector(".f-main .f-empty")).not.toBeNull();
    expect(text()).not.toContain("Loading");
  });

  it.each([...PAGES, "changes", "settings", "task", "file", "explain", "audit"])("%s says what was not read", async (slug) => {
    await open(slug, "Failed");
    expect(document.querySelector(".f-main .f-notice[role=alert]")!.textContent).toContain("not read");
  });

  it.each(PAGES)("%s offers no change to a reader", async (slug) => {
    await open(slug, "Read-only");
    expect(text()).not.toContain("Loading");
    const names = [...document.querySelectorAll(".f-main button")].map((b) => b.getAttribute("aria-label") ?? b.textContent!);
    expect(names.filter((n) => /^(add|merge|start|stop|restart|review|send|edit|more for|move|must|answer|write)\b/i.test(n))).toEqual([]);
    expect(document.querySelectorAll(".f-main textarea:not(:disabled)").length).toBe(0);
  });

  it.each(PAGES)("%s draws its sample data with no error", async (slug) => {
    const said = [vi.spyOn(console, "error"), vi.spyOn(console, "warn")];
    await open(slug, "Full");
    expect(text()).toContain("HB-");
    expect(document.querySelector(".f-main [role=alert]")).toBeNull();
    for (const spy of said) expect(spy.mock.calls).toEqual([]);
  });

  it.each(["Full", "Empty", "Failed", "Read-only", "Loading"])("now says nothing of a day: %s", async (name) => {
    await open("now", name);
    document.querySelectorAll<HTMLElement>('.f-main [data-key="edit"]').forEach((b) => b.click());
    await settled(20);
    const page = document.querySelector(".f-shell")!;
    const said = [page.textContent!, ...[...page.querySelectorAll("[aria-label], [title], [placeholder]")].flatMap((e) => ["aria-label", "title", "placeholder"].map((a) => e.getAttribute(a) ?? ""))];
    // as the word stands in the text, since a page's parts run together there
    expect(said.filter((t) => /today|tomorrow|yesterday|\bdays?\b/i.test(t))).toEqual([]);
  });

  // a task that heads a row of a list of tasks opens its page, and one that is only mentioned opens over the page
  it.each([
    ["now", ".f-main .f-row > .f-task > a", "page"],
    ["now", ".f-main .f-row a.f-ref[data-ref=task]", "over"],
    ["candidates", ".f-candidate > .f-task > a", "page"],
    ["changes", ".f-change .f-task > a", "page"],
    ["finished", ".f-main .f-task > a", "page"],
    ["agents", ".f-agentpanel h2 a", "over"],
    ["inbox", ".f-ask .head a", "over"],
    ["servers", ".f-main .f-group > h3 a", "over"],
    ["standup", ".f-offer a[data-ref=task]", "over"],
    ["task", ".f-main .part > .f-rows a[data-ref=task]", "over"],
    ["file", ".f-doc-head a", "page"],
    ["explains", ".f-main a[data-ref=task]", "over"],
    ["explain", ".f-facts a[data-ref=task]", "over"],
    ["audit", ".f-main .became a", "over"],
  ])("%s: %s opens its task %s", async (slug, of, where) => {
    await open(slug, "Full");
    const links = [...document.querySelectorAll(of)];
    expect(links.length).toBeGreaterThan(0);
    expect([...new Set(links.map((a) => a.getAttribute("data-opens")))]).toEqual([where]);
  });

  it("opens and closes a log and an agent on a phone, with the browser's history as it was", async () => {
    vi.stubGlobal("matchMedia", (q: string) => Object.assign(new EventTarget(), { matches: q.includes("max-width") }));
    const moves = ["back", "pushState", "replaceState"].map((m) => vi.spyOn(history, m as "back"));

    await open("servers", "Full");
    const at = route.value.q.toString();
    button("Log of web, HB-221").click();
    await settled(100);
    expect(document.querySelector(".f-serverlog h2")).not.toBeNull();
    button("All servers").click();
    await settled(100);
    expect(document.querySelector(".f-serverlog")).toBeNull();
    expect(route.value.q.toString()).toBe(at);
    unmountAll();

    await open("agents", "Full");
    document.querySelector<HTMLElement>("[data-pane=p-HB-219]")!.click();
    await settled(100);
    expect(route.value.q.get("a")).toBe("p-HB-219");
    button("All agents").click();
    await settled(100);
    expect(route.value.q.get("a")).toBeNull();

    for (const m of moves) expect(m).not.toHaveBeenCalled();
    expect(location.href).toBe(before);
  });
});
