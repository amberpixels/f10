import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { render } from "preact";
import { act } from "preact/test-utils";
import { afterEach, describe, expect, it } from "vitest";

import { BoardSchema } from "../../../gen/f10/v1/board_pb";
import { addsToName } from "../format";
import { setEveryone } from "../store";
import { Changes } from "./Board";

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
  act(() => render(<Changes board={board(known)} project="/code/widgets" />, root));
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
    expect(root.querySelector(".change-who")).toBeNull();
    expect(root.textContent).not.toContain("had no change");

    act(() => button(root, "Everyone").click());
    expect(keys(root)).toEqual(["FT-2", "FT-1"]);
    expect([...root.querySelectorAll(".change-who")].map((w) => w.textContent)).toEqual(["ben", "ana"]);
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
    const prs = [...mount().querySelectorAll('[data-ref="pr"]')].map((p) => p.textContent);
    expect(prs).toEqual(["FT-2: Round the totalsPR #12", "PR #11"]);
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
