import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { render } from "preact";
import { afterEach, describe, expect, it, vi } from "vitest";

import { PrRefSchema } from "../../../gen/f10/v1/board_pb";
import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import {
  DayAskSchema,
  DayMovedSchema,
  DaySchema,
  DayTaskSchema,
  DayTaskState,
  ListDaysResponseSchema,
  ProjectDaySchema,
  ProjectLinkSchema,
} from "../../../gen/f10/v1/day_pb";
import { TaskRefSchema } from "../../../gen/f10/v1/tasks_pb";
import { route } from "../router";
import { caller } from "../session";
import { api, dayChanged } from "../store";
import { checked, Me, progress } from "./Me";

const roots: Element[] = [];

function mount(node: preact.ComponentChild) {
  const root = document.createElement("div");
  document.body.append(root);
  render(node, root);
  roots.push(root);
  return root;
}

// two turns: one for the effect to run, one for its read to land
const tick = async () => {
  await new Promise((r) => setTimeout(r));
  await new Promise((r) => setTimeout(r));
};

const ref = (id: string, title = "") => create(TaskRefSchema, { id, title });

const task = (id: string, title: string, o: MessageInitShape<typeof DayTaskSchema> = {}) =>
  create(DayTaskSchema, { task: ref(id, title), state: DayTaskState.PLANNED, ...o });

const pr = (n: number) => create(PrRefSchema, { number: n, url: `https://example.com/pull/${n}` });

const now = Date.UTC(2026, 11, 28, 12, 0);

const alpha = create(ProjectDaySchema, {
  id: "example.com/acme/alpha",
  name: "alpha",
  checkout: "/code/alpha",
  role: "Go library",
  day: create(DaySchema, {
    date: "2026-12-28",
    saved: true,
    next: "A-2",
    tasks: [
      task("A-1", "One", { state: DayTaskState.FINISHED, pr: pr(1) }),
      task("A-2", "Two", { pr: pr(2), after: [ref("A-1", "One")] }),
    ],
    moved: [create(DayMovedSchema, { task: ref("A-3", "Three"), to: "2026-12-29", reason: "users are on" })],
  }),
});

const beta = create(ProjectDaySchema, {
  id: "example.com/acme/beta",
  name: "beta",
  checkout: "/code/beta",
  day: create(DaySchema, { date: "2026-12-28", saved: true, next: "B-1", tasks: [task("B-1", "Uno")] }),
  asks: [create(DayAskSchema, { id: "k1", task: "B-1", text: "1. Merge now? [yes | no]" })],
});

const gamma = create(ProjectDaySchema, {
  id: "example.com/acme/gamma",
  name: "gamma",
  checkout: "/code/gamma",
  error: "its checkout at /code/gamma is gone",
  day: create(DaySchema, { date: "2026-12-28", saved: true, next: "C-1", tasks: [task("C-1", "Ein")] }),
});

const answer = (o: MessageInitShape<typeof ListDaysResponseSchema> = {}) =>
  create(ListDaysResponseSchema, {
    date: "2026-12-28",
    zone: "Europe/Berlin",
    projects: [beta, alpha, gamma],
    links: [
      create(ProjectLinkSchema, { from: beta.id, to: alpha.id, relation: "depends" }),
      create(ProjectLinkSchema, { from: beta.id, to: "example.com/acme/elsewhere", relation: "depends" }),
    ],
    groups: ["work"],
    ...o,
  });

const row = (root: Element, id: string) => root.querySelector(`[data-project="${id}"]`)!;

afterEach(() => {
  for (const r of roots.splice(0)) render(null, r);
  vi.restoreAllMocks();
  document.body.innerHTML = "";
  caller.value = null;
  history.replaceState(null, "", "/");
});

describe("the page of every project's Day", () => {
  it("counts what is done and says how old the last host read is", () => {
    expect(progress(alpha)).toBe("1 of 2 done");
    expect(progress(create(ProjectDaySchema, {}))).toBe("");

    // an unfinished request and no read yet
    expect(checked(alpha, now)).toBe("not checked");
    const read = create(ProjectDaySchema, {
      ...alpha,
      day: create(DaySchema, { ...alpha.day!, checkedAt: timestampFromDate(new Date(now - 2 * 3600_000)) }),
    });
    expect(checked(read, now)).toBe("checked 2h ago");
    const failed = create(ProjectDaySchema, { ...alpha, day: create(DaySchema, { ...alpha.day!, checkError: "rate limited" }) });
    expect(checked(failed, now)).toBe("check failed: rate limited");
    // no request to read: nothing to say
    expect(checked(beta, now)).toBe("");
  });

  it("draws a row per project with its next task, and links each to its own pages", async () => {
    caller.value = create(CallerSchema, { local: true });
    const listDays = vi.spyOn(api.day, "listDays").mockResolvedValue(answer() as never);
    const root = mount(<Me groups={[]} />);
    await tick();

    expect(listDays.mock.calls[0][0]).toEqual({ groups: [] });
    expect([...root.querySelectorAll(".me-row")].map((r) => r.getAttribute("data-project"))).toEqual([beta.id, alpha.id, gamma.id]);

    const a = row(root, alpha.id);
    expect(a.querySelector(".me-name")?.getAttribute("href")).toBe("/project?p=%2Fcode%2Falpha");
    expect(a.querySelector(".day-strip")?.getAttribute("href")).toBe("/day?p=%2Fcode%2Falpha");
    expect(a.querySelector(".me-next")?.textContent).toContain("Two");
    expect(a.textContent).toContain("Go library");
    expect(a.textContent).toContain("1 of 2 done");
    expect(a.querySelector(".me-checked")?.textContent).toBe("not checked");
    expect(a.querySelector(".me-checked")?.getAttribute("href")).toBe("/day?p=%2Fcode%2Falpha");
    expect(a.querySelector(".me-moved summary")?.textContent).toContain("1 moved to 2026-12-29");
    expect(a.querySelector(".me-moved")?.textContent).toContain("Three");

    // the small timeline: the same circles, no arcs and no numbers
    expect([...a.querySelectorAll(".day-dot")].map((d) => d.getAttribute("data-state"))).toEqual(["finished", "planned"]);
    expect(a.querySelectorAll(".day-next").length).toBe(1);
    expect(a.querySelectorAll(".day-arc, .day-ord, .day-legend").length).toBe(0);

    const b = row(root, beta.id);
    expect(b.querySelector(".me-asks")?.getAttribute("href")).toBe("/inbox");
    expect(b.querySelector(".me-asks")?.textContent).toContain("B-1 waits for an answer");
    // a link to a project that is not on the page is not drawn
    expect(b.querySelector(".me-links")?.textContent).toBe("uses alpha");
    expect(a.querySelector(".me-links")).toBeNull();
  });

  it("shows a project whose checkout is gone with no links into it", async () => {
    caller.value = create(CallerSchema, { local: true });
    vi.spyOn(api.day, "listDays").mockResolvedValue(answer({ notes: ["the atlas did not read"] }) as never);
    const root = mount(<Me groups={[]} />);
    await tick();

    const g = row(root, gamma.id);
    expect(g.textContent).toContain("its checkout at /code/gamma is gone");
    expect(g.querySelector(".me-name")).toBeNull();
    expect(g.querySelector(".day-strip")).toBeNull();
    expect(root.querySelector(".me-note")?.textContent).toBe("the atlas did not read");
  });

  it("reads again when a Day changes", async () => {
    caller.value = create(CallerSchema, { local: true });
    const listDays = vi.spyOn(api.day, "listDays").mockResolvedValue(answer() as never);
    mount(<Me groups={[]} />);
    await tick();
    expect(listDays).toHaveBeenCalledTimes(1);

    dayChanged.value++;
    await tick();
    expect(listDays).toHaveBeenCalledTimes(2);
  });

  it("narrows to a group through the address", async () => {
    caller.value = create(CallerSchema, { local: true });
    const listDays = vi.spyOn(api.day, "listDays").mockResolvedValue(answer() as never);
    const root = mount(<Me groups={["work"]} />);
    await tick();
    expect(listDays.mock.calls[0][0]).toEqual({ groups: ["work"] });

    const select = root.querySelector("select")!;
    expect(select.value).toBe("work");
    select.value = "";
    select.dispatchEvent(new Event("change", { bubbles: true }));
    expect(route.value.path).toBe("/me");
    expect(route.value.q.getAll("g")).toEqual([]);

    select.value = "work";
    select.dispatchEvent(new Event("change", { bubbles: true }));
    expect(route.value.q.getAll("g")).toEqual(["work"]);
  });

  it("names every group when the address narrows to several", async () => {
    caller.value = create(CallerSchema, { local: true });
    const listDays = vi.spyOn(api.day, "listDays").mockResolvedValue(answer() as never);
    const root = mount(<Me groups={["work", "side"]} />);
    await tick();
    expect(listDays.mock.calls[0][0]).toEqual({ groups: ["work", "side"] });

    const select = root.querySelector("select")!;
    expect(select.selectedOptions[0].textContent).toBe("work, side");
    expect(select.selectedOptions[0].disabled).toBe(true);
  });

  it("says so when nothing is planned and nobody waits", async () => {
    caller.value = create(CallerSchema, { local: true });
    vi.spyOn(api.day, "listDays").mockResolvedValue(answer({ projects: [], links: [] }) as never);
    const root = mount(<Me groups={[]} />);
    await tick();
    expect(root.textContent).toContain("No project has a Day for today");
  });
});
