import { useState } from "preact/hooks";
import { afterEach, describe, expect, it, vi } from "vitest";

import { type Choice, Menu, SearchField, Select } from ".";
import { marked, mount, press, q, settled, type, unmountAll } from "./testing";

afterEach(unmountAll);

function Pick({ options, start, onChange }: { options: Choice[]; start: string; onChange?: (v: string) => void }) {
  const [v, set] = useState(start);
  return <Select label="Office" options={options} value={v} onChange={(x) => (set(x), onChange?.(x))} />;
}

const key = () => q<HTMLButtonElement>(".f-select .box");
const open = () => key().getAttribute("aria-expanded") === "true";

describe("Menu", () => {
  it("opens, moves, picks and closes by keyboard, and gives the focus back", async () => {
    const tomorrow = vi.fn();
    const back = vi.fn();
    const never = vi.fn();
    mount(
      <Menu
        label="More for HB-1"
        items={[
          { label: "Move to tomorrow", onSelect: tomorrow },
          { label: "Start again", onSelect: never, disabled: true },
          { label: "Back to candidates", onSelect: back, danger: true },
        ]}
      />,
    );
    const trigger = q<HTMLButtonElement>("button");
    expect(trigger.getAttribute("aria-label")).toBe("More for HB-1");
    await settled();
    trigger.focus();
    await press("ArrowDown");
    expect(trigger.getAttribute("aria-expanded")).toBe("true");
    expect(q("[role=menu]").contains(document.activeElement)).toBe(true);
    expect(marked()).toBe("Move to tomorrow");
    await press("ArrowDown");
    expect(marked()).toBe("Back to candidates");
    await press("Home");
    expect(marked()).toBe("Move to tomorrow");
    await press("End");
    await press("Enter");
    expect(back).toHaveBeenCalledTimes(1);
    expect(trigger.getAttribute("aria-expanded")).toBe("false");
    expect(document.activeElement).toBe(trigger);

    await press("ArrowDown");
    await press("m");
    expect(marked()).toBe("Move to tomorrow");
    await press("Escape");
    expect(trigger.getAttribute("aria-expanded")).toBe("false");
    expect(document.activeElement).toBe(trigger);
    await press("ArrowDown");
    expect(await press("Tab")).toBe(false);
    expect(trigger.getAttribute("aria-expanded")).toBe("false");
    expect(tomorrow).not.toHaveBeenCalled();
    expect(never).not.toHaveBeenCalled();
  });
});

describe("Select", () => {
  const few: Choice[] = [
    { value: "Opus", group: "Claude" },
    { value: "Sonnet", group: "Claude" },
    { value: "Local", group: "Other", disabled: true, hint: "Not set up here" },
    { value: "Zed", group: "Other" },
  ];

  it("answers the arrows, Home, End, a first letter, Enter, Escape and Tab", async () => {
    const onChange = vi.fn();
    mount(<Pick options={few} start="Opus" onChange={onChange} />);
    await settled();
    key().focus();
    await press("ArrowDown");
    expect(open()).toBe(true);
    expect(marked()).toBe("Opus");
    await press("ArrowDown");
    expect(marked()).toBe("Sonnet");
    // the arrows skip what cannot be picked
    await press("ArrowDown");
    expect(marked()).toBe("Zed");
    await press("Home");
    expect(marked()).toBe("Opus");
    await press("End");
    expect(marked()).toBe("Zed");
    await press("s");
    expect(marked()).toBe("Sonnet");
    await press("Enter");
    expect(onChange.mock.calls).toEqual([["Sonnet"]]);
    expect(open()).toBe(false);
    expect(document.activeElement).toBe(key());
    expect(key().textContent).toBe("Sonnet");

    await press("ArrowDown");
    await press("End");
    await press("Escape");
    expect(open()).toBe(false);
    expect(document.activeElement).toBe(key());
    await press("ArrowDown");
    // the browser takes Tab on from the key
    expect(await press("Tab")).toBe(false);
    expect(open()).toBe(false);
    expect(document.activeElement).toBe(key());
    expect(onChange).toHaveBeenCalledTimes(1);
  });

  it("names its groups and says why an option is off", async () => {
    const onChange = vi.fn();
    mount(<Pick options={few} start="Opus" onChange={onChange} />);
    await settled();
    key().click();
    await settled();
    expect([...document.querySelectorAll(".head")].map((h) => h.textContent)).toEqual(["Claude", "Other"]);
    const claude = q("[role=group]");
    expect(document.getElementById(claude.getAttribute("aria-labelledby")!)!.textContent).toBe("Claude");
    expect(claude.querySelectorAll("[role=option]").length).toBe(2);
    const off = [...document.querySelectorAll<HTMLElement>("[role=option]")][2];
    expect(off.getAttribute("aria-disabled")).toBe("true");
    expect(off.textContent).toContain("Not set up here");
    off.click();
    await settled();
    expect(onChange).not.toHaveBeenCalled();
  });

  it("ties its hint to its key", () => {
    mount(<Select label="Flow" options={["a"]} value="a" hint="How far it goes" onChange={() => {}} />);
    expect(document.getElementById(key().getAttribute("aria-describedby")!)!.textContent).toBe("How far it goes");
  });

  const nine = ["Athens", "Berlin", "Cairo", "Dublin", "Kyiv", "Lisbon", "New York", "New Delhi", "Oslo"];

  it("has a Find field past eight options alone", () => {
    mount(<Pick options={nine.slice(1)} start="Berlin" />);
    expect(q(".f-select input")).toBeNull();
    unmountAll();
    mount(<Pick options={nine} start="Berlin" />);
    expect(q(".f-select input").getAttribute("aria-label")).toBe("Find in Office");
  });

  it("finds: the first match is marked, a space is text, and Enter picks", async () => {
    const onChange = vi.fn();
    mount(<Pick options={nine} start="Berlin" onChange={onChange} />);
    await settled();
    key().focus();
    await press("ArrowDown");
    const find = q<HTMLInputElement>(".f-select input");
    expect(document.activeElement).toBe(find);
    // a mark that Find then filters away
    await press("ArrowDown");
    expect(marked()).toBe("Cairo");
    await type(find, "new");
    expect(marked()).toBe("New York");
    expect(document.getElementById(find.getAttribute("aria-controls")!)!.getAttribute("role")).toBe("listbox");
    expect(document.getElementById(find.getAttribute("aria-activedescendant")!)!.textContent).toBe("New York");
    for (const k of [" ", "Home", "End"]) expect(await press(k)).toBe(false);
    expect(open()).toBe(true);
    await type(find, "new d");
    expect(marked()).toBe("New Delhi");
    await press("Enter");
    expect(onChange.mock.calls).toEqual([["New Delhi"]]);
    expect(open()).toBe(false);

    // Find is empty the next time
    await press("ArrowDown");
    expect(find.value).toBe("");
    await type(find, "zz");
    expect(q(".f-select").textContent).toContain("Nothing matches");
    await press("Enter");
    await press("Escape");
    expect(open()).toBe(false);
    expect(onChange).toHaveBeenCalledTimes(1);
  });
});

describe("SearchField with suggestions", () => {
  const tasks = [
    { id: "HB-221", title: "Timetable tab that shows delays", why: "Your move" },
    { id: "HB-175", title: "Replace fare sections" },
  ];

  it("marks the first match as one types, and Enter picks it and empties the field", async () => {
    const onPick = vi.fn();
    mount(<SearchField label="Add a task" suggestions={tasks} onPick={onPick} />);
    await settled();
    const el = q<HTMLInputElement>("input");
    await type(el, "delays time");
    expect(el.getAttribute("aria-expanded")).toBe("true");
    expect(marked()).toContain("HB-221");
    expect(await press("Enter")).toBe(true);
    expect(onPick.mock.calls).toEqual([[tasks[0]]]);
    expect(el.value).toBe("");
    // the same one again, by its id
    await type(el, "221");
    await press("Enter");
    expect(onPick).toHaveBeenCalledTimes(2);
  });

  it("marks the first match after a click opened the list too", async () => {
    const onPick = vi.fn();
    mount(<SearchField label="Add a task" suggestions={tasks} onPick={onPick} />);
    await settled();
    const el = q<HTMLInputElement>("input");
    el.focus();
    el.click();
    await settled();
    expect(el.getAttribute("aria-expanded")).toBe("true");
    await type(el, "fare");
    expect(marked()).toContain("HB-175");
    await press("Enter");
    expect(onPick.mock.calls).toEqual([[tasks[1]]]);
    // text that every suggestion holds, which leaves the list as it was
    el.click();
    await settled();
    await type(el, "hb");
    expect(marked()).toContain("HB-221");
    await press("ArrowDown");
    expect(marked()).toContain("HB-175");
  });

  it("closes on Escape and keeps the text", async () => {
    const onPick = vi.fn();
    mount(<SearchField label="Add a task" suggestions={tasks} onPick={onPick} />);
    await settled();
    const el = q<HTMLInputElement>("input");
    await type(el, "hb");
    await press("ArrowDown");
    expect(marked()).toContain("HB-175");
    await press("Escape");
    expect(el.getAttribute("aria-expanded")).toBe("false");
    expect(el.value).toBe("hb");
    // with the list closed, Enter belongs to the form
    expect(await press("Enter")).toBe(false);
    expect(onPick).not.toHaveBeenCalled();
  });

  it("says that nothing matches and leaves Enter to the form", async () => {
    mount(<SearchField label="Add a task" suggestions={tasks} onPick={vi.fn()} />);
    await settled();
    const el = q<HTMLInputElement>("input");
    await type(el, "FT-9");
    expect(document.body.textContent).toContain("No task matches");
    expect(await press("Enter")).toBe(false);
    expect(el.value).toBe("FT-9");
  });
});
