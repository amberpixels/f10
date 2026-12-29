import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { render } from "preact";
import { act } from "preact/test-utils";
import { afterEach, describe, expect, it } from "vitest";

import { BoardSchema, WindowSchema } from "../../../gen/f10/v1/board_pb";
import { addsToName, ago } from "../format";
import { setEveryone } from "../store";
import { Changes, kindOf, spanLine, Whose } from "./Board";

const at = (h: number) => timestampFromDate(new Date(Date.UTC(2026, 11, 29, h)));

const board = (readerKnown: boolean) =>
  create(BoardSchema, {
    readerKnown,
    feed: {
      quiet: { count: 3 },
      rows: [
        {
          key: "FT-1",
          group: "updated",
          summary: "2 commits",
          mine: true,
          at: at(9),
          who: { person: "ana" },
          task: { ref: { id: "FT-1", title: "Add the index" } },
          pr: { number: 11, title: "FT-1: Add the index", url: "https://x.test/pull/11" },
        },
        {
          key: "FT-2",
          group: "finished",
          summary: "merged",
          at: at(12),
          who: { person: "ben" },
          task: { ref: { id: "FT-2", title: "Show the totals" } },
          pr: { number: 12, title: "FT-2: Round the totals", url: "https://x.test/pull/12" },
        },
      ],
    },
  });

function mount(known = true): HTMLElement {
  const root = document.createElement("div");
  document.body.append(root);
  act(() => render(
      <>
        <Whose board={board(known)} />
        <Changes board={board(known)} project="/code/widgets" />
      </>,
      root,
    ));
  return root;
}

const keys = (root: HTMLElement) => [...root.querySelectorAll<HTMLElement>("[data-change]")].map((r) => r.dataset.change);
const button = (root: HTMLElement, word: string) => [...root.querySelectorAll("button")].find((b) => b.textContent === word)!;

afterEach(() => {
  document.body.innerHTML = "";
  setEveryone(false);
  localStorage.clear();
});

describe("the changes page", () => {
  it("opens on the reader's own, and Everyone shows all of them with names", () => {
    const root = mount();
    expect(keys(root)).toEqual(["FT-1"]);
    expect(root.querySelector(".m")!.textContent).toBe("2 commits");
    expect(root.textContent).toContain("Everyone shows 1 more.");
    expect(root.textContent).not.toContain("had no change");

    act(() => button(root, "Everyone").click());
    expect(keys(root)).toEqual(["FT-2", "FT-1"]);
    expect([...root.querySelectorAll(".m > :first-child")].map((w) => w.textContent)).toEqual(["ben: merged", "ana: 2 commits"]);
    expect(root.textContent).not.toContain("more.");
    expect(localStorage.getItem("f10.changes.everyone")).toBe("1");
  });

  it("shows everyone's and says why when the reader is unknown", () => {
    const root = mount(false);
    expect(keys(root)).toEqual(["FT-2", "FT-1"]);
    expect(root.querySelector("button")).toBeNull();
    expect(root.textContent).toContain("neither a host login nor a git email");
  });

  it("shows a request's title only where it adds to the task's name", () => {
    setEveryone(true);
    const root = mount();
    expect([...root.querySelectorAll("li .m")].map((m) => m.textContent)).toEqual(["ben: mergedFT-2: Round the totals", "ana: 2 commits"]);
    expect([...root.querySelectorAll('[data-ref="pr"]')].map((p) => p.textContent)).toEqual(["PR #12", "PR #11"]);
  });

  it("names a request with no task by its title, and says when nothing of the reader's changed", () => {
    const b = create(BoardSchema, {
      readerKnown: true,
      feed: { rows: [{ key: "#7", group: "new-tasks", summary: "opened", at: at(9), pr: { number: 7, title: "Fix a typo", url: "https://x.test/pull/7" } }] },
    });
    const root = document.createElement("div");
    document.body.append(root);
    act(() => render(<Changes board={b} project="/code/widgets" />, root));
    expect(root.querySelector(".f-empty")!.textContent).toContain("Everyone shows 1.");

    act(() => setEveryone(true));
    expect(root.querySelector("li .t")!.textContent).toBe("Fix a typo");
    expect(root.querySelector("li .m")!.textContent).toBe("Nobody named: opened");
    expect(root.querySelector("li .kind")!.textContent).toBe("New");
  });

  it("says a kind in a word, and which days the page is of", () => {
    expect(["started", "updated", "reviewed", "finished", "new-tasks"].map(kindOf)).toEqual(["Started", "Updated", "Reviewed", "Finished", "New"]);
    const now = new Date(2026, 11, 29, 15);
    const day = (d: number, end?: number) =>
      create(WindowSchema, {
        since: timestampFromDate(new Date(2026, 11, d)),
        end: end ? timestampFromDate(new Date(2026, 11, end)) : undefined,
      });
    expect(spanLine("/code/widgets", day(29), now)).toBe("What happened in widgets today.");
    expect(spanLine("/code/widgets", day(28, 29), now)).toBe("What happened in widgets on Mon 28 Dec.");
    expect(spanLine("/code/widgets", day(25), now)).toBe("What happened in widgets since Fri 25 Dec.");
    expect(spanLine("/code/widgets", undefined, now)).toBe("What happened in widgets.");
  });
});

describe("ago", () => {
  it("says how long within a day, and the date after", () => {
    const now = new Date(2026, 11, 29, 15).getTime();
    const s = (n: number) => ago(timestampFromDate(new Date(now - n * 1000)), now);
    expect([59, 60, 3599, 3600, 86_399, 86_400, 400 * 86_400].map(s)).toEqual([
      "just now",
      "1 min ago",
      "59 min ago",
      "1 h ago",
      "23 h ago",
      "28 Dec",
      "24 Nov 2025",
    ]);
  });
});

describe("addsToName", () => {
  it("ignores ids, the commit type, case and punctuation", () => {
    expect(addsToName("FT-1: add the index.", "Add the index")).toBe(false);
    expect(addsToName("[FT-1] Add the index", "Add the index")).toBe(false);
    expect(addsToName("feat(db): add the index", "Add the index")).toBe(false);
    expect(addsToName("FT-1+FT-2: Add the index", "Add the index")).toBe(false);
    expect(addsToName("FT-1: Add the index, part 2", "Add the index")).toBe(true);
    expect(addsToName("Fix a typo", "")).toBe(true);
  });
});
