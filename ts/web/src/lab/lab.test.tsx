import { render } from "preact";
import { describe, expect, it, vi } from "vitest";

import { navigate, route } from "../router";
import { parts, rank } from "./fuzzy";
import { isPaletteKey, Palette } from "./Palette";
import { fileHref } from "./Run";
import { Runs } from "./Runs";
import { byFile } from "./Search";
import { statusEntries } from "./Tree";
import { isBinary, lang, shown } from "./Viewer";

const paths = [
  "cli/internal/lab/api.go",
  "cli/internal/lab/api_test.go",
  "cli/cmd/f10/main.go",
  "ts/web/src/lab/Viewer.tsx",
  "docs/cli.md",
];

const bytes = (s: string) => new TextEncoder().encode(s);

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
  it("lists a run whose summary misses every optional field", () => {
    const el = document.createElement("div");
    render(
      <Runs
        runs={[
          { id: "bare", title: "" },
          { id: "full", title: "full", summary: { pass: false, cost_usd: 1.5, duration_ms: 61000, agent: "opus" } },
        ]}
      />,
      el,
    );
    const rows = [...el.querySelectorAll("tbody tr")].map((r) => r.textContent);
    expect(rows).toEqual(["bare", "fullopusFAIL$1.501m1s"]);
  });
});
