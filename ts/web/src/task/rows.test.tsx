import { create } from "@bufbuild/protobuf";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { BoardTaskSchema, BundleMemberSchema, PrRefSchema, ProgressSchema, RowSchema, WhereSchema } from "../../../gen/f10/v1/board_pb";
import { DayTaskSchema } from "../../../gen/f10/v1/day_pb";
import { TaskRefSchema } from "../../../gen/f10/v1/tasks_pb";
import { mount, unmountAll } from "../kit/testing";
import { known, knowing } from "../testing";
import { Bundle } from "./Bundle";
import { TaskList } from "./TaskList";
import { rowTask, type TaskItem, TaskRow } from "./TaskRow";

const P = "/code/widgets";

beforeEach(() => knowing(known("widgets"), known("gadgets")));
const item = (id: string, o?: Parameters<typeof create<typeof ProgressSchema>>[1], mine = false): TaskItem => ({
  task: { id, title: `Title of ${id}` },
  progress: o && create(ProgressSchema, { step: "built", ...o }),
  mine,
});

afterEach(unmountAll);

describe("TaskList", () => {
  it("groups by whose move it is, in the given order, with no empty group", () => {
    const root = mount(
      <TaskList
        project={P}
        tasks={[
          item("FT-1", { mover: "blocked", move: "waiting on the checks" }),
          item("FT-2", { mover: "person", viewer: true, move: "merge it" }),
          item("FT-3", { mover: "agent" }),
          item("FT-4", { mover: "person", who: "Mara", move: "approve it" }, true),
          item("FT-5", { move: "ships with FT-2" }),
          item("FT-6"),
          item("FT-7", { mover: "person", move: "start it" }, true),
        ]}
      />,
    );
    const groups = [...root.querySelectorAll("section")].map((s) => [
      s.getAttribute("aria-label"),
      s.querySelector("h3 .n")!.textContent,
      ...[...s.querySelectorAll("li")].map((li) => li.getAttribute("data-task")),
    ]);
    expect(groups).toEqual([
      ["Your move", "2", "FT-2", "FT-7"],
      ["With agents", "1", "FT-3"],
      ["Waiting on others", "2", "FT-1", "FT-4"],
      ["No move known", "2", "FT-5", "FT-6"],
    ]);
    expect(mount(<TaskList project={P} tasks={[item("FT-3", { mover: "agent" })]} />).querySelectorAll("section")).toHaveLength(1);
  });

  it("takes each row's parts from the page", () => {
    const root = mount(
      <TaskList
        project={P}
        tasks={[item("FT-1", { mover: "person", viewer: true }), item("FT-2", { mover: "agent" })]}
        lines={(t) => [{ text: `after ${t.task!.id}`, tone: "warn" }]}
        action={(t) => t.progress?.viewer && <button>Merge</button>}
        children={(t) => t.task!.id === "FT-2" && <p>opened</p>}
      />,
    );
    const [one, two] = root.querySelectorAll("li");
    expect(one.querySelector(".act")!.textContent).toBe("Merge");
    expect(one.querySelector(".f-warn")!.textContent).toBe("after FT-1");
    expect(one.querySelector(".under")).toBeNull();
    expect(two.querySelector("button")).toBeNull();
    expect(two.querySelector(".under")!.textContent).toBe("opened");
  });
});

describe("TaskRow", () => {
  it("says in words what the question mark after a step means", () => {
    const row = mount(<TaskRow item={item("FT-1", { step: "reviewed", guessed: true, mover: "agent" })} project={P} />);
    expect(row.querySelector(".m")!.textContent).toBe("AgentCommits after the review are not counted here.");
  });

  it("keeps a place for each link, taken or not", () => {
    const url = "https://github.com/acme/widgets/issues/1";
    const places = (item: TaskItem) => [...mount(<TaskRow item={item} project={P} />).querySelectorAll(".links > span")].map((s) => [s.className, s.childElementCount]);
    expect(places({ task: { id: "FT-1", url }, pr: { number: 34 } })).toEqual([["pr", 1], ["tracker", 1]]);
    expect(places({ task: { id: "FT-1", url } })).toEqual([["pr", 0], ["tracker", 1]]);
    expect(places({ title: "No task", pr: { number: 34 } })).toEqual([["pr", 1], ["tracker", 0]]);
  });

  it("says You where no heading does, and to a screen reader under one", () => {
    const t = item("FT-1", { mover: "person", viewer: true, move: "merge it" });
    expect(mount(<TaskRow item={t} project={P} />).querySelector(".m")!.textContent).toBe("You: merge it");
    const under = mount(<TaskRow item={t} project={P} under="you" />).querySelector(".m")!;
    expect(under.querySelector(".f-sr")!.textContent).toBe("You: ");
    expect(under.textContent).toBe("You: Merge it");
  });

  it("draws the Day's tasks as they come, and a board's row through rowTask", () => {
    const ref = create(TaskRefSchema, { id: "FT-1", title: "One", url: "https://github.com/acme/widgets/issues/1" });
    const pr = create(PrRefSchema, { number: 34, url: "https://github.com/acme/widgets/pull/34", state: "open" });
    const day = mount(<TaskRow item={create(DayTaskSchema, { task: ref, pr })} project={P} />);
    const board = rowTask(create(RowSchema, { key: "FT-1", mine: true, task: create(BoardTaskSchema, { ref }), where: create(WhereSchema, { pr }) }));
    expect(board.mine).toBe(true);
    for (const root of [day, mount(<TaskRow item={board} project={P} />)])
      expect([...root.querySelectorAll("a")].map((a) => a.getAttribute("aria-label") ?? a.textContent)).toEqual([
        "FT-1 One",
        "PR #34 on GitHub, open, opens in a new tab",
        "FT-1 in GitHub, opens in a new tab",
      ]);
    expect(rowTask(create(RowSchema, { key: "FT-8" })).task).toEqual({ id: "FT-8" });
  });

  it("goes by the request's title where no task is named", () => {
    const pr = create(PrRefSchema, { number: 34, title: "Fix a typo", url: "https://github.com/acme/widgets/pull/34" });
    const item = rowTask(create(RowSchema, { key: "#34", where: create(WhereSchema, { pr }) }));
    const root = mount(<TaskList tasks={[item, { title: "Another" }]} project={P} />);
    expect([...root.querySelectorAll("li .t")].map((t) => t.textContent)).toEqual(["Fix a typo", "Another"]);
    expect([...root.querySelectorAll("a")].map((a) => a.getAttribute("href"))).toEqual([pr.url]);
    expect(rowTask(create(RowSchema, { key: "#35" })).title).toBe("#35");
  });
});

describe("Bundle", () => {
  const member = (id: string, move: string, shipsWith = "") => create(BundleMemberSchema, { task: { id }, progress: { step: "built", move, about: { what: move, shipsWith } } });

  it("leaves out that its tasks ship together, and keeps any other move", () => {
    const members = [member("FT-1", "review it"), member("FT-2", "goes out with FT-1", "FT-1"), member("FT-3", "goes out with FT-9", "FT-9")];
    const root = mount(<Bundle members={members} project={P} open />);
    expect([...root.querySelectorAll(".f-row")].map((r) => r.querySelector(".f-moveline")?.textContent ?? "")).toEqual(["Review it", "", "Goes out with FT-9"]);
    // nobody signs off and nothing can be done, so there is no column for it
    expect(root.querySelector(".keys, button")).toBeNull();
  });
});
