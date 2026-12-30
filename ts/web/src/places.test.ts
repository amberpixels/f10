import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

import { OLD as WORDS, type Place, readAddress, writeAddress } from "./places";
import { switchPlace, tabOf } from "./shell/pages";
import { navigate } from "./router";

const read = (to: string) => {
  const url = new URL(to, "http://x");
  return readAddress(url.pathname, url.searchParams);
};

describe("an address", () => {
  const PLACES: [string, Place, tab: string][] = [
    ["/widgets/now", { page: "now" }, "now"],
    ["/widgets/now/finished", { page: "finished" }, "now"],
    ["/widgets/now/finished/2026-12-29", { page: "finished", date: "2026-12-29" }, "now"],
    ["/widgets/inbox", { page: "inbox" }, "inbox"],
    ["/widgets/agents", { page: "agents" }, "agents"],
    ["/widgets/candidates", { page: "candidates" }, "candidates"],
    ["/widgets/changes", { page: "changes" }, "changes"],
    ["/widgets/servers", { page: "servers" }, "servers"],
    ["/widgets/settings", { page: "settings" }, "settings"],
    ["/widgets/tasks/ABC-12", { page: "task", task: "ABC-12" }, ""],
    ["/widgets/tasks/ABC-12/demo", { page: "demo", task: "ABC-12" }, ""],
    ["/widgets/tasks/ABC-12/files/plan/ABC-12.md", { page: "file", task: "ABC-12", kind: "plan", name: "ABC-12.md" }, ""],
    ["/widgets/tasks/ABC-12/files/findings/ABC-12.1/2", { page: "file", task: "ABC-12", kind: "findings", name: "ABC-12.1/2" }, ""],
    ["/widgets/tasks/ABC-12/files/demo/shots/50%25%20off%3F.png", { page: "file", task: "ABC-12", kind: "demo", name: "shots/50% off?.png" }, ""],
    ["/widgets/records/explains", { page: "explains" }, "explains"],
    ["/widgets/records/audits", { page: "audits" }, "explains"],
    ["/widgets/records/explains/archive/ABC-1", { page: "explain", name: "archive/ABC-1" }, "explains"],
    ["/widgets/records/explains/run", { page: "explain", name: "run" }, "explains"],
    ["/widgets/records/explains/run/r1", { page: "run", run: "r1" }, "explains"],
    ["/widgets/records/audits/v1.2", { page: "audit", name: "v1.2" }, "explains"],
  ];

  it.each(PLACES)("%s is one place, written the same", (to, place, tab) => {
    expect(read(to)).toMatchObject({ name: "widgets", ref: "", place });
    expect(writeAddress("widgets", place)).toBe(to);
    expect(tabOf(place)).toBe(tab);
  });

  it("of a pick names no project and lights no tab", () => {
    expect(read("/pick/p1")).toMatchObject({ name: "", place: { page: "pick", id: "p1" } });
    expect(writeAddress("widgets", { page: "pick", id: "p1" })).toBe("/pick/p1");
    expect(tabOf({ page: "pick", id: "p1" })).toBe("");
  });

  it("keeps in its query only how the page is shown", () => {
    expect(writeAddress("widgets", { page: "agents" }, { a: "w1:p2", x: "", y: undefined })).toBe("/widgets/agents?a=w1%3Ap2");
    expect([...read("/widgets/records/explains?q=a+b").q]).toEqual([["q", "a b"]]);
  });

  it("with no project's name is one for a section alone", () => {
    expect(writeAddress("", { page: "inbox" })).toBe("/inbox");
    expect(writeAddress("", { page: "task", task: "ABC-1" })).toBeUndefined();
    expect(writeAddress("", { page: "explains" })).toBeUndefined();
  });

  it("of no page is the landing page, and a stray % is no error", () => {
    for (const to of ["/", "/widgets", "/widgets/nowhere", "/widgets/tasks"]) expect(read(to).place, to).toEqual({ page: "home" });
    expect(readAddress("/widgets/tasks/50%", new URLSearchParams()).place).toEqual({ page: "task", task: "50%" });
    expect(read("/WIDGETS/now").name).toBe("widgets");
  });
});

/** Every address from before an address named its project, and the one it leads to. */
const OLD: [string, string][] = [
  ["/now?p=%2Fcode%2Fwidgets", "/widgets/now"],
  ["/now?root=%2Fcode%2Fwidgets&builtin=1", "/widgets/now?builtin=1"],
  ["/day?p=x", "/widgets/now"],
  ["/day?p=x&d=2026-12-28", "/widgets/now/finished/2026-12-28"],
  ["/finished?p=x", "/widgets/now/finished"],
  ["/finished?p=x&until=2026-12-14", "/widgets/now/finished?until=2026-12-14"],
  ["/finished?p=x&d=2026-12-28&builtin=1", "/widgets/now/finished/2026-12-28?builtin=1"],
  ["/inbox?p=x", "/widgets/inbox"],
  ["/agents?p=x&a=w1", "/widgets/agents?a=w1"],
  ["/candidates?p=x", "/widgets/candidates"],
  ["/project?p=x", "/widgets/candidates"],
  ["/board?p=x", "/widgets/changes"],
  ["/servers?p=x&s=web&t=ABC-1", "/widgets/servers?s=web&t=ABC-1"],
  ["/settings?p=x&set=1", "/widgets/settings?set=1"],
  ["/explains?p=x&q=stack", "/widgets/records/explains?q=stack"],
  ["/audits?p=x", "/widgets/records/audits"],
  ["/explain?p=x&n=archive%2FABC-1", "/widgets/records/explains/archive/ABC-1"],
  ["/explain?p=x&run=r1", "/widgets/records/explains/run/r1"],
  ["/audit?p=x&n=autumn", "/widgets/records/audits/autumn"],
  ["/task?p=x&t=ABC-12", "/widgets/tasks/ABC-12"],
  ["/demo?p=x&t=ABC-12", "/widgets/tasks/ABC-12/demo"],
  ["/artifact?p=x&t=ABC-12&k=plan&n=ABC-12.md", "/widgets/tasks/ABC-12/files/plan/ABC-12.md"],
  ["/pick?id=p1", "/pick/p1"],
];

describe("an old address", () => {
  it.each(OLD)("%s is %s", (old, now) => {
    const { name, ref, place, q } = read(old);
    expect(name).toBe("");
    expect(ref).toBe(new URL(old, "http://x").searchParams.get("p") ?? new URL(old, "http://x").searchParams.get("root") ?? "");
    expect(writeAddress("widgets", place, q)).toBe(now);
  });

  it("of a panel opens it, and holds the project by its name while one is asked for", () => {
    expect(read("/capture?p=x").place).toEqual({ page: "panel", panel: "new" });
    expect(read("/start").place).toEqual({ page: "panel", panel: "start" });
    expect(writeAddress("widgets", { page: "panel", panel: "start" })).toBe("/start?p=widgets");
  });
});

describe("a word the app uses itself", () => {
  it("is no project's name for the daemon", () => {
    const go = readFileSync(join(import.meta.dirname, "../../../cli/internal/projectname/projectname.go"), "utf8");
    const reserved = [.../reserved = map\[string\]bool\{([^}]*)\}/.exec(go)![1].matchAll(/"(\w+)": true/g)].map((m) => m[1]);
    expect(reserved).toEqual(expect.arrayContaining([...Object.keys(WORDS), "pick", "records", "tasks", "design", "assets"]));
  });
});

describe("another project", () => {
  it.each([
    ["/widgets/changes", "changes"],
    ["/widgets/servers", "servers"],
    ["/widgets/records/audits/a", "audits"],
    ["/widgets/records/explains/run/r1", "explains"],
  ])("opens from %s on %s", (from, page) => {
    navigate(from);
    expect(switchPlace()).toEqual({ page });
  });

  it("opens on the landing page from a task, a file, a pick or what was finished", () => {
    for (const from of ["/widgets/tasks/A-1", "/widgets/tasks/A-1/files/plan/A-1", "/pick/p1", "/widgets/now/finished", "/"]) {
      navigate(from);
      // the first page this token may use
      expect(switchPlace(), from).toEqual({ page: "inbox" });
    }
  });
});
