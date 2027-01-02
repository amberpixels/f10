import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { render } from "preact";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { ArtifactNoteSchema, ArtifactTone, type BrowsedArtifact, BrowsedArtifactSchema } from "../../../gen/f10/v1/artifacts_pb";
import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import { P as PROC } from "../api";
import { firstPicture } from "../demo";
import { mount, q, settled, type, unmountAll } from "../kit/testing";
import type { Filter } from "../places";
import { byDay } from "../records/ArtifactList";
import { navigate, route } from "../router";
import { caller } from "../session";
import { rows } from "../shell/pages";
import { api, setProject } from "../store";
import { known, knowing } from "../testing";
import { ArtifactView } from "./Artifact";
import { ArtifactsView } from "./Artifacts";

const P = "/code/widgets";
const min = (n: number) => timestampFromDate(new Date(Date.now() - n * 60_000));

const file = (kindName: string, keptAs: string, name: string, o: { title?: string; label?: string; task?: string; ago?: number } = {}) =>
  create(BrowsedArtifactSchema, {
    key: { kindName, keptAs, name }, label: o.label ?? "Plan", title: o.title ?? "", written: min(o.ago ?? 1),
    task: (o.task ?? keptAs) ? { id: o.task ?? keptAs, title: o.title } : undefined,
  });
const many = (n: number) => Array.from({ length: n }, (_, i) => file("plan", `FT-${i + 1}`, `FT-${i + 1}`, { title: `Title ${i + 1}` }));

const all = (sel: string) => [...document.querySelectorAll<HTMLElement>(sel)].map((e) => e.textContent);
const button = (text: string) => [...document.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent === text)!;
const path = () => location.pathname + location.search;

type Asked = { filter: string; query: string; limit: number };
type Keys = { artifacts: NonNullable<BrowsedArtifact["key"]>[] };
/** What the daemon lists, and every call for the list under the demos. */
let files: BrowsedArtifact[] = [];
let demos: BrowsedArtifact[] = [];
let asked: Asked[] = [];
const notes = vi.fn();
const artifact = vi.fn();

beforeEach(() => {
  knowing(known("widgets"), known("gadgets"));
  caller.value = create(CallerSchema, { local: true });
  setProject(P);
  files = demos = [];
  asked = [];
  vi.spyOn(api.artifacts, "browseArtifacts").mockImplementation((async (r: Asked) => {
    if (r.filter === "demo" && r.limit === 4) return { artifacts: demos, total: demos.length };
    asked.push(r);
    return { artifacts: files.slice(0, r.limit), total: files.length };
  }) as never);
  notes.mockReset().mockResolvedValue({ notes: [] });
  vi.spyOn(api.artifacts, "getArtifactNotes").mockImplementation(notes as never);
  artifact.mockReset().mockRejectedValue(new ConnectError("no such file", Code.NotFound));
  vi.spyOn(api.artifacts, "getArtifact").mockImplementation(artifact as never);
  vi.spyOn(api.explains, "listExplainRuns").mockResolvedValue({ runs: [] } as never);
  vi.spyOn(api.runs, "listSkillRuns").mockResolvedValue({ runs: [] } as never);
  vi.spyOn(api.agents, "listAgents").mockResolvedValue({ agents: [] } as never);
  vi.spyOn(api.agents, "listWorkspaces").mockResolvedValue({ workspaces: [] } as never);
});

afterEach(() => {
  unmountAll();
  vi.restoreAllMocks();
  localStorage.clear();
});

/** Page is the view as the app draws it, by the address that is up. */
function Page() {
  const [, , , filter] = route.value.path.split("/");
  return <ArtifactsView project={P} filter={filter as Filter | undefined} query={route.value.q.get("q") ?? ""} />;
}
const open = async (to = "/widgets/artifacts") => {
  navigate(to);
  const root = mount(<Page />);
  await settled();
  return root;
};

describe("its row in the sidebar", () => {
  it("is there for a token that may list the files", () => {
    expect(rows().more.map((r) => r.label)).toContain("Artifacts");
    caller.value = create(CallerSchema, { procedures: [PROC.card] });
    expect(rows().more.map((r) => r.label)).not.toContain("Artifacts");
    caller.value = create(CallerSchema, { procedures: [PROC.browse] });
    expect(rows().more.map((r) => r.label)).toContain("Artifacts");
  });
});

describe("the list", () => {
  it("opens each file where it is read, and names the task beside it", async () => {
    files = [
      file("plan", "FT-1", "archive/FT-1", { title: "Retry", label: "Earlier plan" }),
      file("demo", "FT-1", "report.html", { title: "Retry", label: "Demo report" }),
      file("explain", "", "archive/fares", { title: "How a fare is picked", label: "Explain", task: "FT-2" }),
      file("audit", "", "autumn", { title: "since v1", label: "Audit" }),
      file("brief", "the-page-hangs", "the-page-hangs", { title: "the-page-hangs", label: "Debug brief", task: "" }),
      file("verdict", "FT-9", "1", { label: "Verdict" }),
    ];
    await open();
    expect([...document.querySelectorAll(".f-artifact .what > a:first-child")].map((a) => [a.getAttribute("href"), a.getAttribute("aria-label")])).toEqual([
      ["/widgets/tasks/FT-1/files/plan/archive/FT-1", "Earlier plan: Retry"],
      ["/widgets/tasks/FT-1/demo", "Demo report: Retry"],
      ["/widgets/artifacts/explains/archive/fares", "Explain: How a fare is picked"],
      ["/widgets/artifacts/audits/autumn", "Audit: since v1"],
      ["/widgets/tasks/the-page-hangs/files/brief/the-page-hangs", "Debug brief: the-page-hangs"],
      ["/widgets/tasks/FT-9/files/verdict/1", "Verdict: FT-9"],
    ]);
    // a file of no task links none, and one whose title is not known says the id once
    expect(all(".f-artifact .what")).toEqual(["Retry FT-1", "Retry FT-1", "How a fare is picked FT-2", "since v1", "the-page-hangs", "FT-9"]);
  });

  it("tells two explains of one thing apart by their question", async () => {
    files = ["", "why a delay?"].map((asked, i) => create(BrowsedArtifactSchema, { ...file("explain", "", `e${i}`, { title: "Fares", label: "Explain" }), asked }));
    await open();
    expect(all(".f-artifact .what")).toEqual(["Fares", "FaresAsked: why a delay?"]);
  });

  it("stands by day, with the number of each day that is whole", async () => {
    const at = (d: number, h: number) => create(BrowsedArtifactSchema, { written: timestampFromDate(new Date(2026, 4, d, h)) });
    const days = byDay([at(5, 9), at(5, 0), at(4, 23), at(3, 12), at(3, 8)], new Date(2026, 4, 5, 10));
    expect(days.map((d) => [d.day, d.files.length])).toEqual([["Today", 2], ["Yesterday", 1], ["3 May", 2]]);

    files = many(60);
    await open();
    expect(all(".f-group h2")).toEqual(["Today"]);
    button("Show 10 more").click();
    await settled();
    expect(asked.at(-1)).toMatchObject({ limit: 100 });
    expect(all(".f-group h2")).toEqual(["Today60"]);
  });

  it("has words of its own for nothing at all, for a kind and for a search", async () => {
    await open();
    expect(q(".f-empty").textContent).toContain("Nothing is written down yet");
    unmountAll();
    await open("/widgets/artifacts/audits");
    expect(q(".f-empty").textContent).toContain("No audit is saved yet");
    unmountAll();
    await open("/widgets/artifacts?q=grace");
    expect(q(".f-empty").textContent).toBe('Nothing matches "grace"');
  });

  it("says what was not read", async () => {
    vi.mocked(api.artifacts.browseArtifacts).mockRejectedValue(new ConnectError("the disk is gone", Code.Internal));
    await open();
    expect(q(".f-notice").textContent).toContain("The files were not read: the disk is gone");
  });
});

describe("the filter and the search", () => {
  it("are both in the address, and a filter keeps the search", async () => {
    files = many(1);
    const root = await open("/widgets/artifacts?q=retry");
    expect(asked.at(-1)).toMatchObject({ filter: "", query: "retry" });
    const key = button("Reviews");
    key.focus();
    key.click();
    render(<Page />, root);
    await settled();
    expect(path()).toBe("/widgets/artifacts/reviews?q=retry");
    expect(asked.at(-1)).toMatchObject({ filter: "findings", query: "retry", limit: 50 });
    expect(document.activeElement).toBe(button("Reviews"));
    expect(button("Reviews").getAttribute("aria-pressed")).toBe("true");
    await type(q<HTMLInputElement>("[role=searchbox]"), "");
    render(<Page />, root);
    await settled(260);
    expect(path()).toBe("/widgets/artifacts/reviews");
    expect(asked.at(-1)).toMatchObject({ filter: "findings", query: "" });
  });

  it("drop a late answer to an older search", async () => {
    let late = (_: unknown) => {};
    vi.mocked(api.artifacts.browseArtifacts).mockImplementation(((r: Asked) =>
      r.query === "gr" ? new Promise((done) => (late = done)) : Promise.resolve({ artifacts: [file("plan", "FT-1", "FT-1", { title: `About ${r.query}` })], total: 1 })) as never);
    await open("/widgets/artifacts/plans");
    const field = q<HTMLInputElement>("[role=searchbox]");
    await type(field, "gr");
    await settled(260);
    await type(field, "grace");
    await settled(260);
    late({ artifacts: [file("plan", "FT-2", "FT-2", { title: "Old" })], total: 1 });
    await settled();
    expect(all(".f-artifact b")).toEqual(["About grace"]);
  });

  it("follow an address that lost its search, as the sidebar's has", async () => {
    files = many(1);
    const root = await open("/widgets/artifacts?q=grace");
    navigate("/widgets/artifacts");
    render(<Page />, root);
    await settled(260);
    expect(q<HTMLInputElement>("[role=searchbox]").value).toBe("");
    expect(asked.at(-1)).toMatchObject({ query: "" });
  });
});

describe("the notes", () => {
  const note = (key: BrowsedArtifact["key"], text: string, tone = ArtifactTone.GOOD) => create(ArtifactNoteSchema, { key, text, tone });

  it("come after the rows, in their own colour", async () => {
    files = [file("findings", "FT-1", "1", { title: "Retry" }), file("plan", "FT-1", "FT-1", { title: "Retry" })];
    let give = (_: unknown) => {};
    notes.mockReturnValue(new Promise((done) => (give = done)));
    await open();
    expect(all(".f-artifact .note")).toEqual(["", ""]);
    give({ notes: [note(files[0].key, "3 found, 3 fixed")] });
    await settled();
    expect(all(".f-artifact .note")).toEqual(["3 found, 3 fixed", ""]);
    expect(q(".f-artifact .note").className).toContain("f-ok");
  });

  it("are asked for once for a file, a hundred at a time, and an explain's again", async () => {
    files = [...many(150), file("explain", "", "fares", { title: "Fares" })];
    notes.mockImplementation(async (r: Keys) => ({ notes: r.artifacts.map((k) => note(k, `On ${k.name}`)) }));
    await open();
    button("Show 50 more").click();
    await settled();
    button("Show 50 more").click();
    await settled();
    button("Show 1 more").click();
    await settled();
    expect(notes.mock.calls.map(([r]) => r.artifacts.length)).toEqual([50, 50, 50, 1]);
    expect(all(".f-artifact .note").filter(Boolean).length).toBe(151);

    notes.mockClear();
    files = [create(BrowsedArtifactSchema, { ...files[0], written: min(0) }), ...files.slice(1)];
    document.dispatchEvent(new Event("visibilitychange"));
    await settled();
    expect(notes.mock.calls.map(([r]) => r.artifacts.map((k: { name: string }) => k.name))).toEqual([["FT-1", "fares"]]);
    unmountAll();

    notes.mockClear();
    await open("/widgets/artifacts?q=x");
    vi.mocked(api.artifacts.browseArtifacts).mockResolvedValue({ artifacts: files, total: files.length } as never);
    document.dispatchEvent(new Event("visibilitychange"));
    await settled();
    expect(Math.max(...notes.mock.calls.map(([r]) => r.artifacts.length))).toBe(100);
  });

  it("that fail leave the rows, and the notes that came before", async () => {
    files = many(60);
    notes.mockImplementationOnce(async (r: Keys) => ({ notes: r.artifacts.map((k) => note(k, "Good")) })).mockRejectedValue(new ConnectError("gone", Code.Unavailable));
    await open();
    button("Show 10 more").click();
    await settled();
    expect(all(".f-artifact").length).toBe(60);
    expect(all(".f-artifact .note").filter(Boolean).length).toBe(50);
    expect(document.querySelector("[role=alert]")).toBeNull();
  });
});

describe("the latest demos", () => {
  const report = (html: string) => ({ artifact: { contentType: "text/html" }, content: new TextEncoder().encode(html) });

  it("are pictures over the whole list alone", async () => {
    files = many(1);
    demos = [
      file("demo", "FT-31", "report.html", { title: "Retry" }),
      file("demo", "FT-32", "report.html", { title: "No image" }),
      file("demo", "FT-33", "report.url", { title: "Published" }),
      file("demo", "FT-34", "report.html", { title: "Not an image" }),
    ];
    artifact.mockImplementation(async (r: { task: string; name: string }) => {
      if (r.name === "shots/one.png") return { artifact: { contentType: r.task === "FT-31" ? "image/png" : "text/html" }, content: new Uint8Array([1]) };
      return report(r.task === "FT-32" ? "<p>words</p>" : '<p>a</p><img src="./shots/one.png"><img src="two.png">');
    });
    vi.spyOn(URL, "createObjectURL").mockReturnValue("blob:one");
    await open();
    expect([...document.querySelectorAll(".f-demos li")].map((li) => [li.querySelector("a")!.getAttribute("href"), li.querySelector("img")?.getAttribute("src"), li.querySelector("b")!.textContent])).toEqual([
      ["/widgets/tasks/FT-31/demo", "blob:one", "Retry"],
      ["/widgets/tasks/FT-32/demo", undefined, "No image"],
      ["/widgets/tasks/FT-33/demo", undefined, "Published"],
      ["/widgets/tasks/FT-34/demo", undefined, "Not an image"],
    ]);
    // no screenshot but the first, and none of a demo with no report here
    expect(artifact.mock.calls.map(([r]) => `${r.task} ${r.name}`)).not.toContain("FT-31 two.png");
    expect(artifact.mock.calls.some(([r]) => r.task === "FT-33")).toBe(false);
    unmountAll();

    for (const to of ["/widgets/artifacts/demos", "/widgets/artifacts?q=retry"]) {
      await open(to);
      expect(document.querySelector(".f-demos"), to).toBeNull();
      unmountAll();
    }
  });

  it("have no section in a project with none", async () => {
    files = many(1);
    await open();
    expect(document.querySelector(".f-demos")).toBeNull();
  });

  it("take the report's first image, and never one on another site", () => {
    expect(firstPicture('<img src="a/../b%20c.png?x=1"><img src="d.png">')).toEqual({ name: "b c.png" });
    expect(firstPicture('<img src="../../plans/FT-1.md">')).toEqual({ name: "plans/FT-1.md" });
    expect(firstPicture('<img src="data:image/png;base64,AA">')).toEqual({ url: "data:image/png;base64,AA" });
    for (const src of ["https://x.test/a.png", "//x.test/a.png", "/a.png", "javascript:0", "data:text/html,x"]) expect(firstPicture(`<img src="${src}"><img src="b.png">`), src).toBeNull();
    expect(firstPicture("<p>none</p>")).toBeNull();
  });
});

describe("a file of no task", () => {
  it("has no link to one on its page", async () => {
    for (const [task, noTask] of [["the-page-hangs", true], ["UTF-8", true], ["FT-1", false]] as const) {
      artifact.mockResolvedValue({ artifact: { title: "Debug brief", contentType: "text/markdown" }, content: new TextEncoder().encode("Text"), noTask });
      mount(<ArtifactView root={P} task={task} kind="brief" name={task} />);
      await settled();
      expect(!!document.querySelector("[data-ref=task]"), task).toBe(!noTask);
      unmountAll();
    }
  });
});
