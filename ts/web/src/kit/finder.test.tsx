import { useState } from "preact/hooks";
import { afterEach, describe, expect, it, vi } from "vitest";

import { Finder, PickList, type PickRow, SidePanel, usePick } from ".";
import { marked, mount, press, q, settled, type, unmountAll } from "./testing";

afterEach(unmountAll);

const rows: PickRow[] = [
  { id: "HB-1", title: "One" },
  { id: "HB-2", title: "Two" },
  { id: "HB-3", title: "Three" },
];

let more = (_: PickRow[]) => {};

function Over({ onPick }: { onPick: (r: PickRow) => void }) {
  const [open, setOpen] = useState(false);
  const [text, setText] = useState("");
  const [list, setList] = useState(rows);
  more = setList;
  return (
    <>
      <button onClick={() => setOpen(true)}>Open</button>
      <Finder label="Find a task" open={open} onClose={() => setOpen(false)} text={text} onInput={setText} rows={list} onPick={onPick} />
    </>
  );
}

const field = () => q<HTMLInputElement>(".f-finder input");

describe("Finder", () => {
  it("opens on its field, moves the mark with the arrows and picks with Enter", async () => {
    const onPick = vi.fn();
    mount(<Over onPick={onPick} />);
    const key = q<HTMLButtonElement>("button");
    key.focus();
    key.click();
    await settled();
    expect(document.activeElement).toBe(field());
    expect(marked()).toContain("HB-1");
    expect(document.getElementById(field().getAttribute("aria-activedescendant")!)?.textContent).toContain("HB-1");
    await press("ArrowUp");
    expect(marked()).toContain("HB-3");
    await press("ArrowDown");
    await press("ArrowDown");
    expect(marked()).toContain("HB-2");
    await press("Enter");
    expect(onPick.mock.calls.map(([r]) => r.id)).toEqual(["HB-2"]);
    await press("Escape");
    expect(q(".f-finder")).toBeNull();
    expect(document.activeElement).toBe(key);
  });

  it("keeps the mark on its row when others arrive, and starts anew with the text", async () => {
    mount(<Over onPick={vi.fn()} />);
    q<HTMLButtonElement>("button").click();
    await settled();
    await press("ArrowDown");
    more([{ id: "HB-0", title: "Zero" }, ...rows]);
    await settled();
    expect(marked()).toContain("HB-2");
    // a row that goes leaves the mark to what took its place
    more([{ id: "HB-9", title: "Nine" }, rows[2]]);
    await settled();
    expect(marked()).toContain("HB-3");
    more(rows);
    await type(field(), "o");
    expect(marked()).toContain("HB-1");
  });

  it("starts each opening on the first row", async () => {
    mount(<Over onPick={vi.fn()} />);
    for (let i = 0; i < 2; i++) {
      q<HTMLButtonElement>("button").click();
      await settled();
      expect(marked()).toContain("HB-1");
      await press("ArrowDown");
      expect(marked()).toContain("HB-2");
      await press("Escape");
    }
  });

  it("picks nothing that is off, nor while a word is composed", async () => {
    const onPick = vi.fn();
    mount(<Over onPick={onPick} />);
    q<HTMLButtonElement>("button").click();
    await settled();
    field().dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", isComposing: true, bubbles: true }));
    more([{ id: "act", title: "Asking", act: true, off: true }]);
    await settled();
    await press("Enter");
    q(".f-picks .opt").click();
    expect(onPick).not.toHaveBeenCalled();
  });

  it("closes alone over a side panel", async () => {
    const onPanel = vi.fn();
    mount(
      <SidePanel title="New task" open onClose={onPanel}>
        <input aria-label="Title" />
        <Over onPick={vi.fn()} />
      </SidePanel>,
    );
    await settled();
    [...document.querySelectorAll("button")].find((b) => b.textContent === "Open")!.click();
    await settled();
    expect(document.activeElement).toBe(field());
    await press("Escape");
    expect(q(".f-finder")).toBeNull();
    expect(q(".f-drawer")).not.toBeNull();
    expect(onPanel).not.toHaveBeenCalled();
  });
});

describe("PickList", () => {
  it("serves a text area that keeps the focus", async () => {
    const onPick = vi.fn();
    function Mention() {
      const pick = usePick({ rows, text: "", onPick, onEnter: (r) => r && onPick(r) });
      return (
        <>
          <textarea {...(pick.field as object)} />
          <PickList label="Tasks" {...pick.list} />
        </>
      );
    }
    mount(<Mention />);
    const area = q<HTMLTextAreaElement>("textarea");
    area.focus();
    await press("ArrowDown");
    await press("Enter");
    expect(onPick.mock.calls.map(([r]) => r.id)).toEqual(["HB-2"]);
    expect(document.activeElement).toBe(area);
  });
});
