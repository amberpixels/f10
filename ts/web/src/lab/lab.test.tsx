import { render } from "preact";
import { describe, expect, it, vi } from "vitest";

import { href, navigate, route } from "../router";
import { parts, rank } from "./fuzzy";
import { isPaletteKey, Palette } from "./Palette";
import type { ComparedFile, Status, Step } from "./api";
import { fileHref, stepHref } from "./Run";
import { againstSides, Compare, compareHref, inTrees, touchMark, treeFiles } from "./Compare";
import { pairProblem, pick, Runs } from "./Runs";
import { byFile } from "./Search";
import { statusEntries } from "./Tree";
import { clock, duration, markLabel, marks, parseLines } from "./steps";
import { Timeline } from "./Timeline";
import { isBinary, item, lang, runSides, shown } from "./Viewer";

const paths = [
  "cli/internal/lab/api.go",
  "cli/internal/lab/api_test.go",
  "cli/cmd/f10/main.go",
  "ts/web/src/lab/Viewer.tsx",
  "docs/cli.md",
];

const bytes = (s: string) => new TextEncoder().encode(s);

/** Long enough for a busy machine, and it ends at once on a quiet one. */
const WAIT = { timeout: 4000 };

describe("rank", () => {
  it("finds a path by an abbreviation across its folders", () => {
    expect(rank(paths, "labapi")[0]!.path).toBe("cli/internal/lab/api.go");
    expect(rank(paths, "vwr")[0]!.path).toBe("ts/web/src/lab/Viewer.tsx");
    expect(rank(paths, "zzz")).toEqual([]);
  });

  it("lists paths in order with no query, up to the limit", () => {
    expect(rank(paths, " ", 2).map((r) => r.path)).toEqual(paths.slice(0, 2));
  });

  it("splits a path at its matched ranges", () => {
    expect(parts("main.go", [0, 1, 5, 7])).toEqual([
      { text: "m", hit: true },
      { text: "ain.", hit: false },
      { text: "go", hit: true },
    ]);
  });
});

describe("palette", () => {
  it("opens on Cmd+P and Ctrl+P, not on Shift or a bare P", () => {
    const key = (init: KeyboardEventInit) => isPaletteKey(new KeyboardEvent("keydown", init));
    expect(key({ key: "p", metaKey: true })).toBe(true);
    expect(key({ key: "P", ctrlKey: true })).toBe(true);
    expect(key({ key: "p", metaKey: true, shiftKey: true })).toBe(false);
    expect(key({ key: "p" })).toBe(false);
  });

  it("moves down on Ctrl+N and back up on Ctrl+P", async () => {
    const el = document.createElement("div");
    render(<Palette paths={paths} onOpen={() => {}} onClose={() => {}} />, el);
    const input = el.querySelector("input")!;
    const tick = () => new Promise((r) => setTimeout(r, 20));
    const press = async (key: string) => {
      input.dispatchEvent(new KeyboardEvent("keydown", { key, ctrlKey: true }));
      await tick();
    };
    const at = () => el.querySelector("li.at")?.textContent;
    await tick();
    await press("n");
    await press("n");
    expect(at()).toBe(paths[2]);
    await press("p");
    expect(at()).toBe(paths[1]);
  });

  it("opens the best match on Enter", () => {
    const el = document.createElement("div");
    const onOpen = vi.fn();
    render(<Palette paths={paths} onOpen={onOpen} onClose={() => {}} />, el);
    const input = el.querySelector("input")!;
    input.value = "mgo";
    input.dispatchEvent(new Event("input"));
    return new Promise<void>((done) =>
      setTimeout(() => {
        input.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter" }));
        expect(onOpen).toHaveBeenCalledWith("cli/cmd/f10/main.go");
        done();
      }),
    );
  });
});

describe("tree", () => {
  it("marks each changed file, deleted ones included, and leaves unchanged ones bare", () => {
    expect(
      statusEntries([
        { path: "a", status: "added" },
        { path: "m", status: "modified" },
        { path: "d", status: "deleted" },
        { path: "u", status: "unchanged" },
      ]),
    ).toEqual([
      { path: "a", status: "added" },
      { path: "m", status: "modified" },
      { path: "d", status: "deleted" },
    ]);
  });
});

describe("viewer", () => {
  it("diffs a modified file, shows the others whole from their side", () => {
    expect(shown("modified", bytes("a"), bytes("b"))).toEqual({ kind: "diff", before: "a", after: "b" });
    expect(shown("added", null, bytes("n"))).toEqual({ kind: "file", text: "n" });
    expect(shown("unchanged", bytes("s"), bytes("s"))).toEqual({ kind: "file", text: "s" });
    expect(shown("deleted", bytes("gone"), null)).toEqual({ kind: "file", text: "gone" });
    expect(shown("added", null, null)).toEqual({ kind: "missing" });
  });

  it("never decodes a binary file", () => {
    const bin = new Uint8Array([0x89, 0x50, 0, 1]);
    expect(isBinary(bin)).toBe(true);
    expect(isBinary(bytes("text"))).toBe(false);
    expect(shown("modified", bytes("a"), bin)).toEqual({ kind: "binary", size: 4 });
  });

  it("highlights the languages the build carries and shows the rest as text", () => {
    expect(lang("cli/main.go")).toBe("go");
    expect(lang("web/App.tsx")).toBe("tsx");
    expect(lang("go.mod")).toBe("text");
    expect(lang("src/lib.rs")).toBe("text");
  });
});

describe("search", () => {
  it("groups matches by file, in the order they came", () => {
    const m = (path: string, line: number) => ({ path, line, text: "" });
    expect(byFile([m("a", 1), m("b", 2), m("a", 3)])).toEqual([
      ["a", [m("a", 1), m("a", 3)]],
      ["b", [m("b", 2)]],
    ]);
  });
});

describe("address", () => {
  it("keeps a run and a file path with #, % and spaces through the query", () => {
    const file = "dir with space/50% #1.md";
    navigate(fileHref("set.run-1", file, "unified", 7));
    const q = route.value.q;
    expect(route.value.path).toBe("/");
    expect([q.get("run"), q.get("file"), q.get("view"), q.get("line")]).toEqual(["set.run-1", file, "unified", "7"]);
    navigate(fileHref("r", "a.go", "split"));
    expect(route.value.q.has("view")).toBe(false);
  });
});

describe("runs", () => {
  it("lists eval runs on eval's set page, each row opening the run in lab", () => {
    const el = document.createElement("div");
    const report = (scenario: string, arm: string, pass: boolean) => ({
      scenario,
      arm,
      pass,
      agent: "opus",
      checks: [{ name: "verify", pass }],
      cost_usd: 1.5,
      duration_ms: 61000,
      version: "1",
      commit: "c",
      at: "",
    });
    render(
      <Runs
        runs={[
          { id: "f10 run", title: "f10 run", summary: report("feature", "f10", true) },
          { id: "raw run", title: "raw run", summary: report("feature", "raw", false) },
          { id: "task", title: "FT-1: a task" },
        ]}
      />,
      el,
    );
    const arms = [...el.querySelectorAll("tr.arm th")].map((h) => h.textContent);
    expect(arms).toEqual(["raw", "f10"]);
    const links = [...el.querySelectorAll("tbody a")].map((a) => a.getAttribute("href"));
    expect(links).toEqual([href("/", { run: "raw run" }), href("/", { run: "f10 run" })]);
    expect(el.querySelector(".marks")?.textContent).toContain("verify");
    expect(el.querySelector(".others a")?.textContent).toBe("FT-1: a task");
  });
});

describe("timeline", () => {
  const steps: Step[] = [
    { n: 0, kind: "text", at_ms: 0, text: "Writing it." },
    { n: 1, kind: "call", at_ms: 61000, dur_ms: 340, tool: "Write", path: "a.go", subject: "a.go", lines: [{ path: "a.go", start: 3, end: 9 }] },
    { n: 2, kind: "call", at_ms: 62000, dur_ms: 4200, tool: "Bash", subject: "go test ./..." },
    { n: 3, kind: "call", at_ms: 63000, tool: "Write", path: "", outside: true, subject: "/elsewhere/p.md" },
    { n: 4, kind: "turn", at_ms: 64000, dur_ms: 190000, cost_usd: 0.84 },
    { n: 5, kind: "call", at_ms: 61500, tool: "Bash", subject: "cat > b.go <<'EOF'", lines: [{ path: "b.go", start: 1, end: 4 }] },
    { n: 6, kind: "call", at_ms: 61600, tool: "Read", path: "c.go", subject: "c.go" },
  ];

  it("reads one line or a range, and refuses anything else", () => {
    expect(parseLines("7")).toEqual({ start: 7, end: 7 });
    expect(parseLines("12-18")).toEqual({ start: 12, end: 18 });
    for (const bad of [null, "", "0", "9-3", "x", "3-"]) expect(parseLines(bad)).toBeUndefined();
  });

  it("puts a range and a step in the address", () => {
    navigate(fileHref("r", "a.go", "split", { start: 3, end: 9 }, 1));
    expect([route.value.q.get("line"), route.value.q.get("step")]).toEqual(["3-9", "1"]);
  });

  it("opens a write at its lines, and keeps the open file for any other step", () => {
    const at = (s: Step) => {
      navigate(stepHref("r", s, "split", "open.go", { start: 5, end: 5 }));
      const q = route.value.q;
      return [q.get("file"), q.get("line"), q.get("step")];
    };
    expect(at(steps[1]!)).toEqual(["a.go", "3-9", "1"]);
    expect(at(steps[2]!)).toEqual(["open.go", "5", "2"]);
    expect(at(steps[3]!)).toEqual(["open.go", "5", "3"]);
    expect(at(steps[5]!)).toEqual(["b.go", "1-4", "5"]);
    expect(at(steps[6]!)).toEqual(["c.go", null, "6"]);
  });

  it("marks each span once, on its last line, naming the last writer first", () => {
    expect(marks([{ start: 4, end: 6, steps: [1, 7] }])).toEqual([{ lineNumber: 6, metadata: { steps: [1, 7] } }]);
    expect(markLabel([1, 3, 7], steps)).toEqual({ last: 7, text: "#7 · also #1, #3" });
    expect(markLabel([1], steps)).toEqual({ last: 1, text: "#1 Write" });
  });

  it("marks a diff on its additions side, and a whole file only when it was added", () => {
    const writers = { spans: [{ start: 1, end: 1, steps: [1] }] };
    const diff = item("a.go", { kind: "diff", before: "x", after: "y" }, "modified", writers);
    expect(diff?.annotations).toEqual([{ lineNumber: 1, side: "additions", metadata: { steps: [1] } }]);
    expect(item("a.go", { kind: "file", text: "y" }, "added", writers)?.annotations).toHaveLength(1);
    expect(item("a.go", { kind: "file", text: "y" }, "unchanged", writers)?.annotations).toEqual([]);
  });

  it("formats clocks and durations", () => {
    expect([clock(61000), duration(340), duration(4200), duration(190000)]).toEqual(["1:01", "340ms", "4.2s", "3m10s"]);
  });

  it("lists text, calls and the turn's end, and picks a call on click", () => {
    const el = document.createElement("div");
    const onPick = vi.fn();
    render(<Timeline steps={steps} selected={1} onPick={onPick} />, el);
    expect(el.querySelector(".say")?.textContent).toBe("Writing it.");
    expect(el.querySelector("li.current .tool")?.textContent).toBe("Write");
    expect(el.querySelector(".end")?.textContent).toBe("end of turn$0.843m10s");
    expect(el.textContent).toContain("outside the repo");
    (el.querySelectorAll(".row")[1] as HTMLButtonElement).click();
    expect(onPick).toHaveBeenCalledWith(steps[2]);
  });
});

describe("compare", () => {
  const run = (id: string, summary?: Record<string, unknown>) => ({ id, title: id, summary });
  const cf = (a: Status, b: Status, same = false): ComparedFile => ({ path: "p", a, b, same });

  it("keeps two picks, replacing the oldest, and lets a pick go", () => {
    expect(pick(pick(pick([], "a"), "b"), "c")).toEqual(["b", "c"]);
    expect(pick(["a", "b"], "a")).toEqual(["b"]);
  });

  it("refuses runs of different scenarios or arms, and leaves an unnamed scenario to the server", () => {
    expect(pairProblem(run("x", { scenario: "s" }), run("y", { scenario: "t" }))).toBe("different scenarios");
    expect(pairProblem(run("x", { scenario: "s", arm: "raw" }), run("y", { scenario: "s", arm: "f10" }))).toBe(
      "different arms",
    );
    expect(pairProblem(run("x", { scenario: "s" }), run("y"))).toBeUndefined();
    expect(pairProblem(run("x", { scenario: "s", agent: "opus:high" }), run("y", { scenario: "s" }))).toBeUndefined();
  });

  it("offers the compare link once two comparable runs are picked", async () => {
    // a checkbox fires change only when it is in the document
    const el = document.body.appendChild(document.createElement("div"));
    const rep = (scenario: string) => ({ scenario, pass: true, checks: [], cost_usd: 0.1, duration_ms: 1000 });
    render(<Runs runs={[run("hi", rep("s")), run("mid", rep("s")), run("other", rep("o"))]} />, el);
    const boxes = [...el.querySelectorAll<HTMLInputElement>("input[type=checkbox]")];
    const click = async (i: number) => {
      boxes[i].click();
      await new Promise((r) => setTimeout(r, 20));
    };
    await click(0);
    await click(2);
    expect(el.querySelector(".pair button")?.textContent).toBe("compare: different scenarios");
    await click(2);
    await click(1);
    expect(el.querySelector(".pair a")?.getAttribute("href")).toBe("/?run=hi&vs=mid");
    expect(el.querySelector("tr.far")?.textContent).toContain("o");
    el.remove();
  });

  it("marks which run touched a file, and = when both left it the same", () => {
    expect(touchMark(cf("unchanged", "unchanged", true))).toBeNull();
    expect(touchMark(cf("modified", "unchanged"))?.text).toBe("A");
    expect(touchMark(cf("unchanged", "added"))?.text).toBe("B");
    expect(touchMark(cf("modified", "modified", true))?.text).toBe("AB=");
    expect(touchMark(cf("modified", "deleted"))).toMatchObject({ text: "AB", title: "A modified, B deleted" });
  });

  it("gives the tree a status only where both runs agree on one", () => {
    expect(treeFiles([{ ...cf("added", "added"), path: "x" }, { ...cf("modified", "deleted"), path: "y" }])).toEqual([
      { path: "x", status: "added", link: undefined },
      { path: "y", status: "unchanged", link: undefined },
    ]);
  });

  it("puts the pair, the file and the view in the address", () => {
    navigate(compareHref("hi", "mid", "a.go", "after", "unified"));
    const q = route.value.q;
    expect([q.get("run"), q.get("vs"), q.get("file"), q.get("cmp"), q.get("view")]).toEqual([
      "hi",
      "mid",
      "a.go",
      "after",
      "unified",
    ]);
    expect(compareHref("hi", "mid", "a.go")).toBe("/?run=hi&vs=mid&file=a.go");
  });

  it("reads each run's own trees, and nothing for a file only the other run added", () => {
    expect(runSides("a", "unchanged")).toEqual({ before: { run: "a", side: "before" }, after: { run: "a", side: "after" } });
    expect(runSides("a", "added").before).toBeNull();
    expect(runSides("a", "deleted").after).toBeNull();
    expect(inTrees("unchanged", "added")).toBe(false);
    expect(inTrees("unchanged", "modified")).toBe(true);
    expect(inTrees("added", "unchanged")).toBe(true);
  });

  it("shows a refusal's reason as the server words it, and any other failure as a load failure", async () => {
    const shown = async (status: number, text: string) => {
      vi.stubGlobal("fetch", async () => new Response(text, { status }));
      const el = document.createElement("div");
      render(<Compare a="hi" b="other" />, el);
      const note = await vi.waitFor(() => {
        const found = el.querySelector(".note.bad");
        expect(found).not.toBeNull();
        return found!;
      }, WAIT);
      vi.unstubAllGlobals();
      return note.textContent;
    };
    expect(await shown(409, "the two runs cannot be compared: different scenarios, s and o\n")).toBe(
      "the two runs cannot be compared: different scenarios, s and o. back to the runs",
    );
    expect(await shown(404, "run \"other\": file does not exist")).toBe(
      'could not load hi against other: run "other": file does not exist. back to the runs',
    );
  });

  it("diffs A's result against B's, an after tree without the file reading as empty", () => {
    expect(againstSides("a", "b", cf("modified", "modified"))).toEqual({
      sides: { before: { run: "a", side: "after" }, after: { run: "b", side: "after" } },
      status: "modified",
    });
    expect(againstSides("a", "b", cf("unchanged", "added"))).toMatchObject({ status: "added", sides: { before: null } });
    expect(againstSides("a", "b", cf("deleted", "unchanged"))).toMatchObject({ status: "added", sides: { before: null } });
    expect(againstSides("a", "b", cf("added", "unchanged"))).toMatchObject({ status: "deleted", sides: { after: null } });
    expect(againstSides("a", "b", cf("modified", "unchanged")).status).toBe("modified");
  });
});
