import { create } from "@bufbuild/protobuf";
import { render } from "preact";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { TaskCardSchema } from "../../../gen/f10/v1/artifacts_pb";
import { BoardSchema, BoardTaskSchema, PrRefSchema, ProgressSchema, RowSchema, WhereSchema } from "../../../gen/f10/v1/board_pb";
import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import { TaskRefSchema } from "../../../gen/f10/v1/tasks_pb";
import { caller } from "../session";
import { api } from "../store";
import { known, knowing } from "../testing";
import { HomeList, matches } from "./Home";
import { PartTick } from "./Task";

const P = "/code/widgets";

beforeEach(() => knowing(known("widgets"), known("gadgets")));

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

describe("the home's row", () => {
  const row = (o: Parameters<typeof create<typeof RowSchema>>[1]) =>
    create(RowSchema, {
      key: "FT-2",
      task: create(BoardTaskSchema, { ref: create(TaskRefSchema, { id: "FT-2", title: "Three quick repairs" }) }),
      stage: "in-review",
      where: create(WhereSchema, { pr: create(PrRefSchema, { number: 34, title: "Repair three things" }) }),
      ...o,
    });

  const draw = (r: ReturnType<typeof row>) => mount(<HomeList board={create(BoardSchema, { rows: [r] })} project={P} query="" found={[]} />);

  it("draws the steps in place of the stage word", () => {
    const r = row({ mine: true, progress: progress({ step: "reviewed", mover: "person", who: "ana", viewer: true, move: "settle 2 open findings" }) });
    const root = draw(r);
    expect(root.querySelector(".f-stepbox")).not.toBeNull();
    expect(root.textContent).not.toContain("In-review");
    expect(root.querySelector("section section")!.getAttribute("aria-label")).toBe("Your move");
    expect(root.querySelector(".m")!.textContent).toBe("You: Settle 2 open findings");
  });

  it("names a teammate whose move it is on the reader's own row", () => {
    const r = row({ mine: true, progress: progress({ step: "reviewed", mover: "person", who: "Mara", move: "approve it" }) });
    expect(draw(r).querySelector(".m")!.textContent).toBe("Mara: approve it");
  });

  it("keeps the stage word for a row with no progress", () => {
    const root = draw(row({}));
    expect(root.querySelector(".f-stepbox")).toBeNull();
    expect(root.querySelector(".m")!.textContent).toBe("In-review");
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
