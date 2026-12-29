import { render } from "preact";
import { afterEach, describe, expect, it, vi } from "vitest";

import { Count, EmptyState, Facts, Log, Notice, Table, Tag } from ".";
import { mount, q, settled, unmountAll } from "./testing";

afterEach(unmountAll);

describe("the plain parts", () => {
  it("counts with a word for a screen reader, and draws no zero", () => {
    expect(mount(<Count n={3} label="agents wait for you" you />).textContent).toBe("3 agents wait for you");
    expect(mount(<Count n={0} label="agents" />).innerHTML).toBe("");
  });

  it("leaves a fact with no value out, and keeps a zero", () => {
    const root = mount(<Facts rows={[["Priority", "High"], ["Status", ""], ["Size", undefined], ["Findings", 0]]} />);
    expect([...root.querySelectorAll("dt")].map((d) => d.textContent)).toEqual(["Priority", "Findings"]);
    expect(mount(<Facts rows={[["Status", ""]]} />).innerHTML).toBe("");
  });

  it("names a table, its columns, and lets a keyboard scroll it", () => {
    mount(<Table label="Batches" columns={[{ key: "id", label: "Batch" }, { key: "n", label: "Tasks", num: true }]} rows={[{ id: "b1", n: 4 }]} />);
    const box = q("[role=region]");
    expect(q(`[id="${box.getAttribute("aria-labelledby")}"]`).textContent).toBe("Batches");
    expect(box.tabIndex).toBe(0);
    expect(document.querySelectorAll('th[scope="col"]')).toHaveLength(2);
    expect(q("td.num").textContent).toBe("4");
  });

  it("interrupts for a failure alone, and gives a warning its own icon", () => {
    const icon = (tone?: "ok" | "warn" | "bad") => {
      const root = mount(<Notice tone={tone}>Said</Notice>);
      return [q("[role]", root).getAttribute("role"), q("path", root).getAttribute("d")];
    };
    const all = [icon(), icon("ok"), icon("warn"), icon("bad")];
    expect(all.map(([role]) => role)).toEqual(["status", "status", "status", "alert"]);
    expect(new Set(all.map(([, d]) => d)).size).toBe(4);
    expect(mount(<Notice fix="Try again.">It failed.</Notice>).textContent).toBe("It failed. Try again.");
  });

  it("says a tag and an empty page in words", () => {
    expect(mount(<Tag tone="ok" icon="check">In today</Tag>).textContent).toBe("In today");
    expect(mount(<EmptyState title="Nothing waits for you" action={<button>Add</button>}>An ask shows here.</EmptyState>).textContent).toBe("Nothing waits for youAn ask shows here.Add");
  });
});

describe("Log", () => {
  it("follows the end until the person scrolls up, and again once they are back", async () => {
    const root = mount(<Log label="Log of web" text="one" />);
    const el = q("pre", root);
    let height = 500;
    Object.defineProperties(el, { scrollHeight: { get: () => height }, clientHeight: { get: () => 100 } });
    const grow = async (text: string) => {
      height += 100;
      render(<Log label="Log of web" text={text} />, root);
      await settled();
    };
    // waits for the effect, however busy the machine is
    const reaches = (top: number) => vi.waitFor(() => expect(el.scrollTop).toBe(top), { timeout: 4000 });
    const scroll = (top: number) => {
      el.scrollTop = top;
      el.dispatchEvent(new Event("scroll"));
    };
    await grow("two");
    await reaches(600);
    scroll(200);
    await grow("three");
    expect(el.scrollTop).toBe(200);
    scroll(590);
    await grow("four");
    await reaches(800);
  });

  it("is a named place a keyboard can reach, with words for no output", () => {
    const el = q("pre", mount(<Log label="Log of web" text="" />));
    expect([el.getAttribute("role"), el.getAttribute("aria-label"), el.tabIndex, el.textContent]).toEqual(["region", "Log of web", 0, "No output yet."]);
  });
});
