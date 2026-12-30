import { useState } from "preact/hooks";
import { afterEach, describe, expect, it, vi } from "vitest";

import { Button, Checkbox, Field, Fold, Icon, OptionGroup, SearchField, Segmented, Skeleton } from ".";
import { iconNames } from "./Icon";
import { leave, mount, press, q, settled, type, unmountAll } from "./testing";

afterEach(unmountAll);

describe("Button", () => {
  it("is a plain button that takes no click while busy", () => {
    const onClick = vi.fn();
    const root = mount(
      <>
        <Button kind="primary" size="large" onClick={onClick}>
          Send
        </Button>
        <Button busy busyLabel="Sending" onClick={onClick}>
          Send
        </Button>
      </>,
    );
    const [idle, busy] = root.querySelectorAll("button");
    expect(idle.type).toBe("button");
    expect(idle.className).toBe("f-btn primary large");
    idle.click();
    busy.click();
    expect(onClick).toHaveBeenCalledTimes(1);
    // it keeps the keyboard's focus
    expect(busy.disabled).toBe(false);
    expect(busy.getAttribute("aria-disabled")).toBe("true");
    expect(busy.getAttribute("aria-busy")).toBe("true");
    expect(busy.textContent).toBe("Sending");
    expect(q(".f-spin", busy)).not.toBeNull();
  });
});

describe("Icon", () => {
  it("draws every name, hidden from a screen reader", () => {
    const root = mount(iconNames.map((n) => <Icon key={n} name={n} />));
    expect(iconNames).toEqual(expect.arrayContaining(["github", "gitlab", "notion", "linear"]));
    for (const svg of root.querySelectorAll("svg")) {
      expect(svg.getAttribute("aria-hidden")).toBe("true");
      expect(q("path", svg).getAttribute("d")).toBeTruthy();
    }
  });
});

describe("Segmented", () => {
  it("says which filter is on and reports another", () => {
    const onChange = vi.fn();
    const root = mount(<Segmented label="Show" options={["Mine", { value: "all", label: "Everyone" }]} value="Mine" onChange={onChange} />);
    expect(q("[role=group]", root).getAttribute("aria-label")).toBe("Show");
    const [mine, all] = root.querySelectorAll("button");
    expect([mine, all].map((b) => b.getAttribute("aria-pressed"))).toEqual(["true", "false"]);
    all.click();
    expect(onChange).toHaveBeenCalledWith("all");
  });
});

describe("Field", () => {
  it("ties its label, hint and error to the input", () => {
    const root = mount(
      <>
        <Field label="Title" hint="A few words" />
        <Field label="Must land by" type="time" hint="In Berlin" error="Write a time, such as 04:00." />
        <Field label="Reply" hideLabel multiline />
      </>,
    );
    const [title, by] = root.querySelectorAll("input");
    expect(q(`label[for="${title.id}"]`, root).textContent).toBe("Title");
    expect(document.getElementById(title.getAttribute("aria-describedby")!)!.textContent).toBe("A few words");
    expect(by.type).toBe("time");
    expect(by.getAttribute("aria-invalid")).toBe("true");
    expect(document.getElementById(by.getAttribute("aria-describedby")!)!.textContent).toBe("Write a time, such as 04:00.");
    expect(root.textContent).not.toContain("In Berlin");
    expect(q("textarea", root).getAttribute("aria-label")).toBe("Reply");
  });

  it("keeps what is typed when the page draws again, and commits once on leaving", async () => {
    const onCommit = vi.fn();
    let again = () => {};
    const Page = () => {
      const [n, set] = useState(0);
      again = () => set(n + 1);
      return <Field label={`Note ${n}`} value="saved" onCommit={onCommit} />;
    };
    const root = mount(<Page />);
    const el = q<HTMLInputElement>("input", root);
    await type(el, "a risk");
    again();
    await settled();
    expect(root.textContent).toContain("Note 1");
    expect(el.value).toBe("a risk");
    expect(onCommit).not.toHaveBeenCalled();
    await leave(el);
    expect(onCommit.mock.calls).toEqual([["a risk"]]);
    // a save that was refused leaves the caller's value, and the field shows it
    expect(el.value).toBe("saved");
  });

  it("keeps what is typed over a defaultValue when the page draws again", async () => {
    let again = () => {};
    const Page = () => {
      const [n, set] = useState(0);
      again = () => set(n + 1);
      return <Field label={`Note ${n}`} defaultValue="start" />;
    };
    const root = mount(<Page />);
    const el = q<HTMLInputElement>("input", root);
    expect(el.value).toBe("start");
    await type(el, "mine");
    again();
    await settled();
    expect(root.textContent).toContain("Note 1");
    expect(el.value).toBe("mine");
  });

  it("commits a time once, whatever change events its parts send, and Enter commits too", async () => {
    const onCommit = vi.fn();
    const root = mount(<Field label="By" type="time" value="04:00" onCommit={onCommit} />);
    const el = q<HTMLInputElement>("input", root);
    el.focus();
    for (const t of ["01:00", "12:00", "12:03", "12:30"]) {
      el.value = t;
      el.dispatchEvent(new Event("input", { bubbles: true }));
      el.dispatchEvent(new Event("change", { bubbles: true }));
    }
    expect(onCommit).not.toHaveBeenCalled();
    await leave(el);
    expect(onCommit.mock.calls).toEqual([["12:30"]]);
    await type(el, "05:15");
    await press("Enter");
    expect(onCommit.mock.calls).toEqual([["12:30"], ["05:15"]]);
    // passing through commits nothing
    onCommit.mockClear();
    await leave(el);
    el.focus();
    await leave(el);
    expect(onCommit).not.toHaveBeenCalled();
  });

  it("reports each keystroke to a caller that follows them", async () => {
    const onInput = vi.fn();
    const root = mount(<Field label="Title" value="" onInput={onInput} />);
    await type(q("input", root), "ab");
    expect(onInput.mock.calls).toEqual([["a"], ["ab"]]);
  });
});

describe("Checkbox and OptionGroup", () => {
  it("are the browser's own inputs, named by their label alone", () => {
    const tick = vi.fn();
    const pick = vi.fn();
    const root = mount(
      <>
        <Checkbox label="Part one" hint="The task stays open." checked={false} onChange={tick} />
        <Checkbox label="Select HB-2" hideLabel checked onChange={tick} />
        <OptionGroup
          legend="How far?"
          value="Ship"
          options={["Ship", { value: "Plan", hint: "No code" }, { value: "Never", disabled: true }]}
          onChange={pick}
        />
      </>,
    );
    const [part, row, ship, plan, never] = root.querySelectorAll("input");
    expect(document.getElementById(part.getAttribute("aria-describedby")!)!.textContent).toBe("The task stays open.");
    part.click();
    expect(tick).toHaveBeenCalledWith(true);
    expect(row.getAttribute("aria-label")).toBe("Select HB-2");
    expect(row.parentElement!.textContent).toBe("");
    // one name makes the browser move between them with the arrows
    expect(ship.name).toBeTruthy();
    expect(plan.name).toBe(ship.name);
    expect(ship.checked).toBe(true);
    expect(never.disabled).toBe(true);
    plan.click();
    expect(pick).toHaveBeenCalledWith("Plan");
  });
});

describe("Fold", () => {
  it("is a details that starts closed", () => {
    const root = mount(<Fold summary="3 merged today">HB-1</Fold>);
    expect(q<HTMLDetailsElement>("details", root).open).toBe(false);
    expect(q("summary", root).textContent).toBe("3 merged today");
  });
});

describe("SearchField without suggestions", () => {
  it("is a plain search box", async () => {
    const onInput = vi.fn();
    const root = mount(<SearchField label="Find a task" value="" onInput={onInput} />);
    const el = q<HTMLInputElement>("input", root);
    expect(el.getAttribute("role")).toBe("searchbox");
    expect(el.getAttribute("aria-label")).toBe("Find a task");
    await type(el, "f");
    expect(onInput).toHaveBeenCalledWith("f");
  });
});

describe("Skeleton", () => {
  it("says that it is loading once, and hides its bars from a screen reader", () => {
    const root = mount(
      <>
        <Skeleton of="tasks" rows={3} ends={[76, 92]} />
        <Skeleton of="panel" quiet />
      </>,
    );
    expect([...root.querySelectorAll("[role=status]")].map((s) => q(".f-sr", s).textContent)).toEqual(["Loading"]);
    // the words of a slow read are for the eye, and only its style holds them back
    expect([...root.querySelectorAll(".slow")].map((s) => [s.textContent, s.getAttribute("aria-hidden")])).toEqual([["Loading", "true"]]);
    expect(root.querySelectorAll(".row").length).toBe(3);
    expect([...root.querySelectorAll<HTMLElement>(".row:first-child .end")].map((e) => e.style.width)).toEqual(["76px", "92px"]);
    for (const bar of root.querySelectorAll(".bar")) expect(bar.closest("[aria-hidden=true]")).not.toBeNull();
  });
});
