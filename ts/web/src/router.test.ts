import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { back, backOver, closeOver, guardMoves, guardSteps, keepApart, navigate, openOver, over, rename, renameOver, route, trail } from "./router";

const settled = () => new Promise((r) => setTimeout(r, 20));
const PAGE = "/widgets/candidates?q=port";
const PLAN = "/widgets/tasks/ABC-12/files/plan/ABC-12.md";
const TASK = "/widgets/tasks/ABC-7";
const page = () => route.value.path + (route.value.q.size ? `?${route.value.q}` : "");

afterEach(() => {
  guardMoves(() => true);
  guardSteps(() => true);
});

/** The same steps in the browser's history and in a sample's own. */
describe.each(["the browser's history", "memory"])("over a page, in %s", (where) => {
  let steps: string[] = [];
  beforeEach(async () => {
    if (where === "memory") keepApart("/widgets/now");
    navigate("/widgets/now");
    navigate(PAGE);
    steps = [];
    await settled();
  });

  const go = async (step: () => void) => {
    step();
    await settled();
    steps.push(over.value);
  };

  it("one thing opens and closes, and the page is told of nothing", async () => {
    const told = vi.fn();
    const stop = route.subscribe(told);
    told.mockClear();
    const scrolled = vi.spyOn(window, "scrollTo");
    scrolled.mockClear();
    await go(() => openOver(PLAN));
    await go(back);
    await go(() => openOver(PLAN));
    await go(closeOver);
    expect(steps).toEqual([PLAN, "", PLAN, ""]);
    expect(told).not.toHaveBeenCalled();
    expect(scrolled).not.toHaveBeenCalled();
    stop();
    await go(back);
    expect(page()).toBe("/widgets/now");
  });

  it("Back is one step, and closing is all of them", async () => {
    await go(() => openOver(PLAN));
    await go(() => openOver(TASK, "Plan"));
    expect(trail.value).toEqual([{ at: PLAN, title: "Plan" }]);
    await go(back);
    expect(trail.value).toEqual([]);
    await go(() => openOver(TASK, "Plan"));
    await go(backOver);
    await go(() => openOver(TASK, "Plan"));
    await go(() => openOver(PLAN, "Task"));
    expect(trail.value.map((s) => s.title)).toEqual(["Plan", "Task"]);
    await go(closeOver);
    expect(over.value).toBe("");
    expect(page()).toBe(PAGE);
    await go(back);
    expect([page(), over.value]).toEqual(["/widgets/now", ""]);
  });

  it("a page that writes its address anew keeps what is over it, by the project's new name too", async () => {
    await go(() => openOver(PLAN));
    rename("/widgets/candidates?q=ports");
    expect([page(), over.value]).toEqual(["/widgets/candidates?q=ports", PLAN]);
    rename("/acme-widgets/candidates");
    expect(over.value).toBe(PLAN.replace("widgets", "acme-widgets"));
    renameOver(TASK);
    expect([page(), over.value]).toEqual(["/acme-widgets/candidates", TASK]);
  });

  it("a link to the page itself closes what is over it, and another page leaves it", async () => {
    await go(() => openOver(PLAN));
    await go(() => navigate(PAGE));
    expect([page(), over.value]).toEqual([PAGE, ""]);
    await go(() => openOver(PLAN));
    await go(() => navigate("/widgets/inbox"));
    expect([page(), over.value]).toEqual(["/widgets/inbox", ""]);
    await go(back);
    expect([page(), over.value]).toEqual([PAGE, PLAN]);
  });

  it("a refused Back keeps it, and going on after the question goes back and adds nothing", async () => {
    await go(() => openOver(PLAN));
    await go(() => openOver(TASK));
    let goOn = () => {};
    guardSteps((left, f) => {
      expect(left).toEqual([`0 ${PLAN}`]);
      goOn = f;
      return false;
    });
    await go(back);
    expect(over.value).toBe(TASK);
    await go(goOn);
    expect(over.value).toBe(PLAN);
    guardSteps(() => true);
    await go(back);
    expect([page(), over.value]).toEqual([PAGE, ""]);
    await go(back);
    expect(page()).toBe("/widgets/now");
  });
});

describe("what is over a page", () => {
  beforeEach(async () => {
    // out of a sample's memory
    vi.resetModules();
  });

  const fresh = async (at: string, state: unknown = null) => {
    history.pushState(null, "", "/widgets/now");
    history.pushState(state, "", at);
    return import("./router");
  };

  it.each([
    [`/widgets/candidates?q=port&over=tasks/ABC-12/files/plan/ABC-12.md`, PLAN],
    [`/widgets/candidates?q=port&over=/gadgets/tasks/ABC-7`, "/gadgets/tasks/ABC-7"],
    [`/pick/p1?over=${TASK}`, TASK],
    [`/widgets/inbox?over=tasks/A-1/files/plan/50%2525%2520off.md`, "/widgets/tasks/A-1/files/plan/50%25%20off.md"],
  ])("%s is read and written the same", async (at, named) => {
    const r = await fresh(at);
    expect(r.over.value).toBe(named);
    expect(r.route.value.q.has("over")).toBe(false);
    r.renameOver(named);
    expect(location.pathname + location.search).toBe(at);
  });

  it.each(["//evil.example/widgets/tasks/FT-1", "/\\evil.example/widgets/tasks/FT-1", "https://evil.example/tasks/FT-1"])("%s leads to no other site", async (at) => {
    const r = await fresh(`/widgets/inbox?over=${encodeURIComponent(at)}`);
    expect(new URL(r.over.value || "/", location.origin).origin).toBe(location.origin);
    expect(r.over.value).not.toContain("evil.example/widgets");
  });

  it("closes in place where the address was opened with it, and leaves no entry behind", async () => {
    const r = await fresh("/widgets/inbox?over=tasks/ABC-7");
    const entries = history.length;
    r.closeOver();
    await settled();
    expect(location.pathname + location.search).toBe("/widgets/inbox");
    expect(history.length).toBe(entries);
    r.openOver(PLAN);
    r.openOver(TASK);
    r.closeOver();
    await settled();
    expect(location.search).toBe("");
  });

  it("follows on from a link it was opened with, and closing still ends at the page alone", async () => {
    const r = await fresh("/widgets/inbox?over=tasks/ABC-7");
    r.openOver(PLAN, "ABC-7");
    r.closeOver();
    await settled();
    expect([location.pathname + location.search, r.over.value]).toEqual(["/widgets/inbox", ""]);
  });

  it("is kept through a reload, with its depth and the way back", async () => {
    let r = await fresh("/widgets/inbox");
    r.openOver(PLAN);
    r.openOver(TASK, "Plan");
    vi.resetModules();
    r = await import("./router");
    expect([r.over.value, r.trail.value]).toEqual([TASK, [{ at: PLAN, title: "Plan" }]]);
    r.closeOver();
    await settled();
    expect(location.pathname + location.search).toBe("/widgets/inbox");
    history.back();
    await settled();
    expect(location.pathname).toBe("/widgets/now");
  });

  it("closes to the page after a jump of two entries was refused", async () => {
    const r = await fresh("/widgets/inbox");
    r.openOver(PLAN);
    r.openOver(TASK);
    r.guardSteps(() => false);
    history.go(-2);
    await settled();
    expect(r.over.value).toBe(TASK);
    r.guardSteps(() => true);
    r.closeOver();
    await settled();
    expect([location.pathname + location.search, r.over.value]).toEqual(["/widgets/inbox", ""]);
    history.back();
    await settled();
    expect(location.pathname).toBe("/widgets/now");
  });

  it("stays on its page after a Back to another page was refused, and closes there", async () => {
    const r = await fresh("/widgets/inbox?over=tasks/ABC-7");
    r.guardMoves(() => false);
    history.back();
    await settled();
    expect(location.pathname + location.search).toBe("/widgets/inbox?over=tasks/ABC-7");
    r.closeOver();
    await settled();
    expect(location.pathname + location.search).toBe("/widgets/inbox");
  });
});
