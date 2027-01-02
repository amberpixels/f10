import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

import { BARE, type Place, readAddress, writeAddress } from "./places";
import { rowOf, switchPlace } from "./shell/pages";
import { navigate } from "./router";

const read = (to: string) => {
  const url = new URL(to, "http://x");
  return readAddress(url.pathname, url.searchParams);
};

describe("an address", () => {
  const PLACES: [string, Place, row: string][] = [
    ["/widgets/home", { page: "home" }, "home"],
    ["/widgets/tasks/finished", { page: "finished" }, "tasks"],
    ["/widgets/tasks/finished/2026-12-29", { page: "finished", date: "2026-12-29" }, "tasks"],
    ["/widgets/notifications", { page: "notifications" }, ""],
    ["/widgets/agents", { page: "agents" }, "agents"],
    ["/widgets/tasks", { page: "tasks" }, "tasks"],
    ["/widgets/changes", { page: "changes" }, ""],
    ["/widgets/apps", { page: "apps" }, "apps"],
    ["/widgets/settings", { page: "settings" }, "settings"],
    ["/widgets/tasks/ABC-12", { page: "task", task: "ABC-12" }, ""],
    ["/widgets/tasks/ABC-12/demo", { page: "demo", task: "ABC-12" }, ""],
    ["/widgets/tasks/ABC-12/files/plan/ABC-12.md", { page: "file", task: "ABC-12", kind: "plan", name: "ABC-12.md" }, ""],
    ["/widgets/tasks/ABC-12/files/findings/ABC-12.1/2", { page: "file", task: "ABC-12", kind: "findings", name: "ABC-12.1/2" }, ""],
    ["/widgets/tasks/ABC-12/files/demo/shots/50%25%20off%3F.png", { page: "file", task: "ABC-12", kind: "demo", name: "shots/50% off?.png" }, ""],
    ["/widgets/artifacts", { page: "artifacts" }, "artifacts"],
    ...(["demos", "plans", "reviews", "explains", "audits", "other"] as const).map((filter): [string, Place, string] => [`/widgets/artifacts/${filter}`, { page: "artifacts", filter }, "artifacts"]),
    ["/widgets/artifacts/explains/archive/ABC-1", { page: "explain", name: "archive/ABC-1" }, "artifacts"],
    ["/widgets/artifacts/explains/run", { page: "explain", name: "run" }, "artifacts"],
    ["/widgets/artifacts/explains/run/r1", { page: "run", run: "r1" }, "artifacts"],
    ["/widgets/artifacts/audits/v1.2", { page: "audit", name: "v1.2" }, "artifacts"],
  ];

  it.each(PLACES)("%s is one place, written the same", (to, place, row) => {
    expect(read(to)).toMatchObject({ name: "widgets", ref: "", place });
    expect(writeAddress("widgets", place)).toBe(to);
    expect(rowOf(place)).toBe(row);
  });

  it("of a pick names no project and lights no row", () => {
    expect(read("/pick/p1")).toMatchObject({ name: "", place: { page: "pick", id: "p1" } });
    expect(writeAddress("widgets", { page: "pick", id: "p1" })).toBe("/pick/p1");
    expect(rowOf({ page: "pick", id: "p1" })).toBe("");
  });

  it("keeps in its query only how the page is shown", () => {
    expect(writeAddress("widgets", { page: "agents" }, { a: "w1:p2", x: "", y: undefined })).toBe("/widgets/agents?a=w1%3Ap2");
    expect([...read("/widgets/artifacts/explains?q=a+b").q]).toEqual([["q", "a b"]]);
  });

  it("with no project's name is one for a section alone", () => {
    for (const page of ["home", "tasks", "artifacts", "apps", "notifications"] as const) {
      expect(writeAddress("", { page })).toBe(`/${page}`);
      expect(read(`/${page}`)).toMatchObject({ name: "", place: { page } });
    }
    expect(writeAddress("", { page: "task", task: "ABC-1" })).toBeUndefined();
    expect(writeAddress("", { page: "explain", name: "a" })).toBeUndefined();
  });

  it("of no page is the landing page, and a stray % is no error", () => {
    expect(read("/widgets/artifacts/nowhere").place).toEqual({ page: "artifacts" });
    for (const to of ["/", "/widgets", "/widgets/nowhere"]) expect(read(to).place, to).toEqual({ page: "landing" });
    expect(readAddress("/widgets/tasks/50%", new URLSearchParams()).place).toEqual({ page: "task", task: "50%" });
    expect(read("/WIDGETS/home").name).toBe("widgets");
  });
});

/** Every address from before an address named its project, and the one it leads to. */
const OLD: [string, string][] = [
  ["/now?p=%2Fcode%2Fwidgets", "/widgets/home"],
  ["/now?root=%2Fcode%2Fwidgets&builtin=1", "/widgets/home?builtin=1"],
  ["/day?p=x", "/widgets/home"],
  ["/day?p=x&d=2026-12-28", "/widgets/tasks/finished/2026-12-28"],
  ["/finished?p=x", "/widgets/tasks/finished"],
  ["/finished?p=x&until=2026-12-14", "/widgets/tasks/finished?until=2026-12-14"],
  ["/finished?p=x&d=2026-12-28&builtin=1", "/widgets/tasks/finished/2026-12-28?builtin=1"],
  ["/inbox?p=x", "/widgets/notifications"],
  ["/agents?p=x&a=w1", "/widgets/agents?a=w1"],
  ["/candidates?p=x", "/widgets/tasks"],
  ["/project?p=x", "/widgets/tasks"],
  ["/board?p=x", "/widgets/changes"],
  ["/servers?p=x&s=web&t=ABC-1", "/widgets/apps?s=web&t=ABC-1"],
  ["/settings?p=x&set=1", "/widgets/settings?set=1"],
  ["/explains?p=x&q=stack", "/widgets/artifacts/explains?q=stack"],
  ["/audits?p=x", "/widgets/artifacts/audits"],
  ["/explain?p=x&n=archive%2FABC-1", "/widgets/artifacts/explains/archive/ABC-1"],
  ["/explain?p=x&run=r1", "/widgets/artifacts/explains/run/r1"],
  ["/audit?p=x&n=autumn", "/widgets/artifacts/audits/autumn"],
  ["/task?p=x&t=ABC-12", "/widgets/tasks/ABC-12"],
  ["/demo?p=x&t=ABC-12", "/widgets/tasks/ABC-12/demo"],
  ["/artifact?p=x&t=ABC-12&k=plan&n=ABC-12.md", "/widgets/tasks/ABC-12/files/plan/ABC-12.md"],
  ["/pick?id=p1", "/pick/p1"],
];

/** Every address that named its project before the pages got the names they have now. */
const RENAMED: [string, string][] = [
  ["/widgets/now", "/widgets/home"],
  ["/widgets/now/finished", "/widgets/tasks/finished"],
  ["/widgets/now/finished/2026-12-29", "/widgets/tasks/finished/2026-12-29"],
  ["/widgets/inbox", "/widgets/notifications"],
  ["/widgets/candidates", "/widgets/tasks"],
  ["/widgets/servers", "/widgets/apps"],
  ["/widgets/records", "/widgets/artifacts"],
  ["/widgets/records/explains", "/widgets/artifacts/explains"],
  ["/widgets/records/explains/archive/ABC-1", "/widgets/artifacts/explains/archive/ABC-1"],
  ["/widgets/records/explains/run/r1", "/widgets/artifacts/explains/run/r1"],
  ["/widgets/records/audits", "/widgets/artifacts/audits"],
  ["/widgets/records/audits/v1.2", "/widgets/artifacts/audits/v1.2"],
  // these kept their names
  ["/widgets/agents", "/widgets/agents"],
  ["/widgets/changes", "/widgets/changes"],
  ["/widgets/settings/flow", "/widgets/settings/flow"],
  ["/widgets/tasks/ABC-12", "/widgets/tasks/ABC-12"],
  ["/widgets/tasks/ABC-12/demo", "/widgets/tasks/ABC-12/demo"],
  ["/widgets/tasks/ABC-12/files/plan/ABC-12.md", "/widgets/tasks/ABC-12/files/plan/ABC-12.md"],
];

describe("an old address", () => {
  it.each(OLD)("%s is %s", (old, now) => {
    const { name, ref, place, q } = read(old);
    expect(name).toBe("");
    expect(ref).toBe(new URL(old, "http://x").searchParams.get("p") ?? new URL(old, "http://x").searchParams.get("root") ?? "");
    expect(writeAddress("widgets", place, q)).toBe(now);
  });

  it.each(RENAMED)("%s is %s, with a query and without", (old, now) => {
    for (const query of ["", "?q=a+b&builtin=1"]) {
      const { name, place, q } = read(old + query);
      expect(name).toBe("widgets");
      expect(writeAddress("widgets", place, q)).toBe(now + query);
    }
  });

  it("of one word is a page, and with more it is the project of that name", () => {
    expect(read("/apps")).toMatchObject({ name: "", place: { page: "apps" } });
    expect(read("/artifacts")).toMatchObject({ name: "", place: { page: "artifacts" } });
    expect(read("/apps/now")).toMatchObject({ name: "apps", place: { page: "home" } });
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
    const reserved = ["reserved", "kept"].flatMap((list) => [...new RegExp(`${list} = map\\[string\\]bool\\{([^}]*)\\}`).exec(go)![1].matchAll(/"(\w+)": true/g)].map((m) => m[1]));
    expect(reserved).toEqual(expect.arrayContaining([...Object.keys(BARE), "pick", "records", "tasks", "design", "assets"]));
  });
});

describe("another project", () => {
  it.each([
    ["/widgets/changes", { page: "changes" }],
    ["/widgets/notifications", { page: "notifications" }],
    ["/widgets/apps", { page: "apps" }],
    ["/widgets/artifacts/plans", { page: "artifacts", filter: "plans" }],
    ["/widgets/artifacts/audits/a", { page: "artifacts", filter: "audits" }],
    ["/widgets/artifacts/explains/run/r1", { page: "artifacts", filter: "explains" }],
  ])("opens from %s on %o", (from, place) => {
    navigate(from);
    expect(switchPlace()).toEqual(place);
  });

  it("opens on the landing page from a task, a file, a pick or what was finished", () => {
    for (const from of ["/widgets/tasks/A-1", "/widgets/tasks/A-1/files/plan/A-1", "/pick/p1", "/widgets/tasks/finished", "/"]) {
      navigate(from);
      // the first page this token may use
      expect(switchPlace(), from).toEqual({ page: "notifications" });
    }
  });
});
