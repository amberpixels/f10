import { create } from "@bufbuild/protobuf";
import { render } from "preact";
import { afterEach, describe, expect, it, vi } from "vitest";

import { TaskCardSchema } from "../../../gen/f10/v1/artifacts_pb";
import { BoardTaskSchema, PartSchema, PrRefSchema, ProgressSchema, RowSchema, WhereSchema } from "../../../gen/f10/v1/board_pb";
import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import { TaskRefSchema } from "../../../gen/f10/v1/tasks_pb";
import { caller } from "../session";
import { api } from "../store";
import { Bar, barLabel, moverWord, stepText } from "./Bar";
import { matches, RowCard } from "./Home";
import { PartTick } from "./Task";

const P = "github.com/acme/widgets";

function mount(node: preact.ComponentChild) {
  const root = document.createElement("div");
  document.body.append(root);
  render(node, root);
  return root;
}

const progress = (o: Parameters<typeof create<typeof ProgressSchema>>[1]) => create(ProgressSchema, o);

afterEach(() => {
  document.body.innerHTML = "";
  caller.value = null;
  vi.restoreAllMocks();
});

describe("Bar", () => {
  it("fills the steps up to the one the task is in", () => {
    const root = mount(<Bar progress={progress({ step: "reviewed", round: 2, mover: "person", who: "ana", move: "settle 1 open finding" })} project={P} />);
    const steps = [...root.querySelectorAll(".bar-step")].map((s) => s.className.replace("bar-step ", ""));
    expect(steps).toEqual(["passed", "passed", "passed", "at", "ahead", "ahead"]);
    expect(root.querySelector(".bar-step-name")!.textContent).toBe("Reviewed · review 2");
    expect(root.querySelector(".bar-move")!.textContent).toBe("▸ ana: settle 1 open finding");
  });

  it("says whose move it is in a word, whatever the colour", () => {
    const who = (p: ReturnType<typeof progress>, mine = false) => moverWord(p, mine);
    expect(who(progress({ mover: "person", who: "ana" }))).toBe("ana");
    expect(who(progress({ mover: "person", who: "ana" }), true)).toBe("you");
    expect(who(progress({ mover: "person", who: "Dan Poe", viewer: true }))).toBe("you");
    expect(who(progress({ mover: "agent" }))).toBe("agent");
    expect(who(progress({ mover: "blocked" }))).toBe("blocked");
    expect(who(progress({ step: "done" }))).toBe("");
  });

  it("tells a blocked bar apart by its word, its mark and its class, and names what it waits on", () => {
    const root = mount(<Bar progress={progress({ step: "built", mover: "blocked", move: "waiting on FT-12" })} project={P} />);
    const bar = root.querySelector(".bar")!;
    expect(bar.classList.contains("mover-blocked")).toBe(true);
    expect(bar.getAttribute("data-mover")).toBe("blocked");
    expect(root.querySelector(".bar-mover")!.textContent).toBe("‖ blocked");
    // the task it waits on is a link by name, like every task on a page
    expect(root.querySelector('.bar-move [data-ref="task"]')).not.toBeNull();
    expect(root.querySelector(".bar-steps")!.getAttribute("aria-label")).toBe("Built, step 3 of 6, blocked: waiting on FT-12");
  });

  it("reads as one sentence for a screen reader", () => {
    expect(barLabel(progress({ step: "ready", mover: "person", who: "ana", move: "sanity check and merge" }), true)).toBe(
      "Ready, step 5 of 6, you: sanity check and merge",
    );
    expect(barLabel(progress({ step: "done" }))).toBe("Done, step 6 of 6");
  });

  it("names the part and lists the merged parts under it", () => {
    const p = progress({
      step: "built",
      part: 2,
      mover: "agent",
      move: "at implement (3 of 9)",
      parts: [create(PartSchema, { number: 10, url: "https://example.com/pull/10" })],
    });
    expect(stepText(p)).toBe("Built · part 2");
    const root = mount(<Bar progress={p} project={P} parts />);
    expect(root.querySelector('.bar-parts a[href="https://example.com/pull/10"]')).not.toBeNull();
    expect(mount(<Bar progress={p} project={P} />).querySelector(".bar-parts")).toBeNull();
  });

  it("shows what a declared part leaves, once", () => {
    const p = progress({ step: "idea", part: 2, mover: "person", move: "the CLI half", left: "the CLI half" });
    const root = mount(<Bar progress={p} project={P} parts />);
    expect(root.textContent).toContain("the CLI half");
    expect(root.textContent).not.toContain("Left:");
  });

  it("draws nothing for a task with no progress", () => {
    expect(mount(<Bar project={P} />).innerHTML).toBe("");
  });
});

describe("the home's row", () => {
  const row = (o: Parameters<typeof create<typeof RowSchema>>[1]) =>
    create(RowSchema, {
      key: "FT-2",
      task: create(BoardTaskSchema, { ref: create(TaskRefSchema, { id: "FT-2", title: "Three quick repairs" }) }),
      stage: "in-review",
      where: create(WhereSchema, { pr: create(PrRefSchema, { number: 34, title: "Repair three things" }) }),
      ...o,
    });

  it("draws the bar in place of the stage word", () => {
    const r = row({ mine: true, progress: progress({ step: "reviewed", mover: "person", who: "ana", move: "settle 2 open findings" }) });
    const root = mount(<RowCard row={r} project={P} />);
    expect(root.querySelector(".bar")).not.toBeNull();
    expect(root.querySelector(".tag")?.textContent).not.toBe("in-review");
    expect(root.querySelector(".bar-mover")!.textContent).toBe("▸ you");
  });

  it("keeps the stage word for a row with no progress", () => {
    const root = mount(<RowCard row={row({})} project={P} />);
    expect(root.querySelector(".bar")).toBeNull();
    expect([...root.querySelectorAll(".tag")].map((t) => t.textContent)).toContain("in-review");
  });

  it("is found by its step and its mover", () => {
    const r = row({ progress: progress({ step: "reviewed", mover: "blocked", move: "waiting on the checks" }) });
    expect(matches(r, "reviewed")).toBe(true);
    expect(matches(r, "blocked")).toBe(true);
    expect(matches(r, "checks")).toBe(true);
    expect(matches(r, "ready")).toBe(false);
  });
});

describe("PartTick", () => {
  const card = (declared: boolean) =>
    create(TaskCardSchema, { partOpen: true, progress: progress({ step: "built", declared, left: declared ? "the CLI half" : "" }) });

  it("declares part one with the line on what is left", async () => {
    caller.value = create(CallerSchema, { local: true });
    const send = vi.spyOn(api.runs, "declarePart").mockResolvedValue({} as never);
    const done = vi.fn();
    const root = mount(<PartTick card={card(false)} project={P} task="FT-2" done={done} />);

    const left = root.querySelector<HTMLInputElement>("input[name=left]")!;
    left.value = " the CLI half ";
    left.dispatchEvent(new Event("input", { bubbles: true }));
    await new Promise((r) => setTimeout(r));

    root.querySelector<HTMLInputElement>("input[type=checkbox]")!.click();
    await new Promise((r) => setTimeout(r));

    expect(send).toHaveBeenCalledWith({ project: P, task: "FT-2", undo: false, left: "the CLI half" });
    expect(done).toHaveBeenCalled();

    // the card read again still says undeclared, and the tick stays
    render(<PartTick card={card(false)} project={P} task="FT-2" done={done} />, root);
    await new Promise((r) => setTimeout(r));
    expect(root.querySelector<HTMLInputElement>("input[type=checkbox]")!.checked).toBe(true);
    expect(root.querySelector("input[name=left]")).toBeNull();

    // so a second click takes it back
    root.querySelector<HTMLInputElement>("input[type=checkbox]")!.click();
    await new Promise((r) => setTimeout(r));
    expect(send).toHaveBeenLastCalledWith({ project: P, task: "FT-2", undo: true, left: "" });
  });

  it("takes a declaration back", async () => {
    const send = vi.spyOn(api.runs, "declarePart").mockResolvedValue({} as never);
    const root = mount(<PartTick card={card(true)} project={P} task="FT-2" done={() => {}} />);
    const box = root.querySelector<HTMLInputElement>("input[type=checkbox]")!;
    expect(box.checked).toBe(true);
    expect(root.querySelector("input[name=left]")).toBeNull();

    box.click();
    await new Promise((r) => setTimeout(r));
    expect(send).toHaveBeenCalledWith({ project: P, task: "FT-2", undo: true, left: "" });
  });
});
