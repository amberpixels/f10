import { useState } from "preact/hooks";
import { afterEach, describe, expect, it, vi } from "vitest";

import { Button, DateField, Field, IconButton, OptionGroup, Popover, Select, SidePanel, Tooltip } from ".";
import { mount, press, q, settled, type, unmountAll } from "./testing";

afterEach(unmountAll);

const tip = () => q("[role=tooltip]")?.textContent;

describe("Tooltip", () => {
  it("shows on keyboard focus, and Escape or leaving hides it", async () => {
    mount(<Tooltip text="Reviewed twice">{(p) => <Button {...p}>Round 2</Button>}</Tooltip>);
    await settled();
    const el = q<HTMLButtonElement>("button");
    await press("Tab"); // what makes the focus after it a keyboard's
    el.focus();
    await settled();
    expect(tip()).toBe("Reviewed twice");
    expect(document.getElementById(el.getAttribute("aria-describedby")!)!.textContent).toBe("Reviewed twice");
    await press("Escape");
    expect(tip()).toBeUndefined();
    el.blur();
    el.focus();
    await settled();
    expect(tip()).toBe("Reviewed twice");
    el.blur();
    await settled(250);
    expect(tip()).toBeUndefined();
  });

  it("repeats an icon key's label for the eye alone", async () => {
    mount(<IconButton icon="copy" label="Copy the id" />);
    await settled();
    await press("Tab");
    q("button").focus();
    await settled();
    expect(tip()).toBe("Copy the id");
    expect(q("button").getAttribute("aria-label")).toBe("Copy the id");
    expect(q("button").hasAttribute("aria-describedby")).toBe(false);
  });
});

describe("Popover", () => {
  it("stays open after a choice, and Escape closes it and gives the focus back", async () => {
    const onChange = vi.fn();
    mount(
      <Popover label="View">
        <OptionGroup legend="Timeline" options={["Line", "Blocks"]} value="Line" onChange={onChange} />
      </Popover>,
    );
    await settled();
    const trigger = q<HTMLButtonElement>("button");
    trigger.focus();
    trigger.click();
    await settled();
    const panel = q("[role=dialog]");
    expect(panel.hidden).toBe(false);
    expect(panel.contains(document.activeElement)).toBe(true);
    q<HTMLInputElement>("input[value=Blocks]").click();
    await settled();
    expect(onChange).toHaveBeenCalledWith("Blocks");
    expect(panel.hidden).toBe(false);
    await press("Escape");
    expect(panel.hidden).toBe(true);
    expect(document.activeElement).toBe(trigger);
  });
});

describe("SidePanel", () => {
  const offices = ["Oslo", "Rome"];

  function Page({ asked, refuse }: { asked: () => void; refuse?: boolean }) {
    const [open, setOpen] = useState(false);
    return (
      <>
        <button id="opener" onClick={() => setOpen(true)}>
          New task
        </button>
        <SidePanel title="New task" open={open} onClose={() => (asked(), !refuse && setOpen(false))}>
          <Field label="Title" />
          <Select label="Office" options={offices} value="Oslo" onChange={() => {}} />
        </SidePanel>
      </>
    );
  }

  const start = async () => {
    await settled();
    await press("Tab");
    q("#opener").focus();
    q("#opener").click();
    await settled();
  };

  it("takes the focus to its first field, and one Escape closes it and gives the focus back", async () => {
    const asked = vi.fn();
    mount(<Page asked={asked} />);
    await start();
    const panel = q("[role=dialog]");
    expect(document.getElementById(panel.getAttribute("aria-labelledby")!)!.textContent).toBe("New task");
    expect(document.activeElement).toBe(q("input", panel));
    await press("Escape");
    expect(asked).toHaveBeenCalledTimes(1);
    expect(q(".f-drawer")).toBeNull();
    expect(document.activeElement).toBe(q("#opener"));
  });

  it("closes a list inside it first", async () => {
    const asked = vi.fn();
    mount(<Page asked={asked} />);
    await start();
    const box = q<HTMLButtonElement>(".f-select .box");
    box.focus();
    await press("ArrowDown");
    expect(box.getAttribute("aria-expanded")).toBe("true");
    await press("Escape");
    expect(box.getAttribute("aria-expanded")).toBe("false");
    expect(asked).not.toHaveBeenCalled();
    await press("Escape");
    expect(asked).toHaveBeenCalledTimes(1);
  });

  it("stays open when the caller does not close it, and asks again", async () => {
    const asked = vi.fn();
    mount(<Page asked={asked} refuse />);
    await start();
    await press("Escape");
    await press("Escape");
    q<HTMLButtonElement>("button[aria-label=Close]").click();
    await settled();
    expect(asked).toHaveBeenCalledTimes(3);
    expect(q(".f-drawer")).not.toBeNull();
  });

  it("starts on its title when it holds no field", async () => {
    mount(
      <SidePanel title="Log" open onClose={() => {}}>
        <p>ready</p>
      </SidePanel>,
    );
    await settled();
    expect(document.activeElement!.textContent).toBe("Log");
  });
});

describe("DateField", () => {
  const committed: string[] = [];

  function Page({ start = "2027-01-14" }: { start?: string }) {
    const [v, set] = useState(start);
    return <DateField label="Day" name="to" value={v} min="2026-12-30" zone="Europe/Berlin" onCommit={(d) => (committed.push(d), set(d))} />;
  }

  const field = async (start?: string) => {
    committed.length = 0;
    mount(<Page start={start} />);
    await settled();
    return q<HTMLInputElement>("input[name=to]");
  };

  const leaves = async (el: HTMLInputElement, text: string) => {
    await type(el, text);
    el.blur();
    await settled();
    return el.value;
  };

  it("takes a typed day on leaving, once", async () => {
    const el = await field();
    await type(el, "2027-03-04");
    expect(committed).toEqual([]);
    el.blur();
    await settled();
    expect(el.value).toBe("2027-03-04");
    expect(committed).toEqual(["2027-03-04"]);
    // Enter takes it too, and leaves the form its Enter
    await type(el, "2027-03-05");
    expect(await press("Enter")).toBe(false);
    expect(committed).toEqual(["2027-03-04", "2027-03-05"]);
  });

  it("raises a day before min, and brings the last one back for text that is no day", async () => {
    const el = await field();
    expect(await leaves(el, "someday")).toBe("2027-01-14");
    expect(await leaves(el, "2027-02-30")).toBe("2027-01-14");
    expect(committed).toEqual([]);
    expect(await leaves(el, "2020-01-01")).toBe("2026-12-30");
    expect(await leaves(el, "")).toBe("");
    expect(await leaves(el, "someday")).toBe("");
    expect(committed).toEqual(["2026-12-30", ""]);
  });

  it("keeps a saved day that is before min when it is only passed", async () => {
    const el = await field("2020-05-05");
    el.focus();
    el.blur();
    await settled();
    expect(el.value).toBe("2020-05-05");
    expect(committed).toEqual([]);
  });

  it("commits min when it is picked over an older saved day", async () => {
    const el = await field("2020-05-05");
    q<HTMLButtonElement>('button[aria-label="Pick a day for Day"]').click();
    await settled(120);
    expect(q("[data-selected]")).toBeNull();
    q('[data-part=table-cell-trigger][data-value="2026-12-30"]').click();
    await settled();
    expect(committed).toEqual(["2026-12-30"]);
    expect(el.value).toBe("2026-12-30");
    expect(document.activeElement).toBe(el);
  });

  it("shows the saved day and what is typed, whatever min and the value do meanwhile", async () => {
    const onCommit = vi.fn();
    let set = (_: { value: string; min: string }) => {};
    const Live = () => {
      const [p, to] = useState({ value: "2027-02-01", min: "2026-12-30" });
      set = to;
      return <DateField label="Day" {...p} onCommit={onCommit} />;
    };
    mount(<Live />);
    await settled();
    const el = q<HTMLInputElement>("input");
    set({ value: "2027-02-01", min: "2027-03-01" });
    await settled();
    expect(el.value).toBe("2027-02-01");
    el.focus();
    el.blur();
    await settled();
    expect(onCommit).not.toHaveBeenCalled();
    await type(el, "2027-05-0");
    set({ value: "2027-04-09", min: "2027-03-01" });
    await settled();
    expect(el.value).toBe("2027-05-0");
  });

  it("moves the calendar by week and month", async () => {
    await field();
    q<HTMLButtonElement>('button[aria-label="Pick a day for Day"]').click();
    await settled(120);
    const at = () => document.activeElement!.getAttribute("data-value");
    for (const [k, day] of [
      ["Home", "2027-01-01"],
      ["End", "2027-01-31"],
      ["PageDown", "2027-02-28"],
      ["PageUp", "2027-01-28"],
      ["ArrowUp", "2027-01-21"],
      ["ArrowLeft", "2027-01-20"],
    ]) {
      await press(k);
      expect(at(), k).toBe(day);
    }
  });

  it("does not take the emptied field until it is left", async () => {
    const el = await field();
    await type(el, "");
    expect(committed).toEqual([]);
    expect(await leaves(el, "someday")).toBe("2027-01-14");
    expect(committed).toEqual([]);
  });

  it("picks from the calendar with the arrows and Enter, in weeks from Monday", async () => {
    const el = await field();
    const trigger = q<HTMLButtonElement>('button[aria-label="Pick a day for Day"]');
    trigger.focus();
    trigger.click();
    await settled(120);
    expect(document.activeElement!.getAttribute("data-value")).toBe("2027-01-14");
    expect(q("th").getAttribute("aria-label")).toBe("Monday");
    await press("ArrowRight");
    await press("ArrowDown");
    expect(document.activeElement!.getAttribute("data-value")).toBe("2027-01-22");
    await press("Enter");
    await settled();
    expect(committed).toEqual(["2027-01-22"]);
    expect(el.value).toBe("2027-01-22");
    expect(document.activeElement).toBe(el);

    trigger.focus();
    trigger.click();
    await settled(120);
    await press("ArrowRight");
    await press("Escape");
    expect(trigger.getAttribute("data-state")).toBe("closed");
    expect(committed).toEqual(["2027-01-22"]);
  });
});
