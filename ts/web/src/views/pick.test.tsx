import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { render } from "preact";
import { afterEach, describe, expect, it, vi } from "vitest";

import { PrRefSchema } from "../../../gen/f10/v1/board_pb";
import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import {
  GetPickResponseSchema,
  PickAnswerSchema,
  PickChoiceSchema,
  PickProjectSchema,
  PickSchema,
  PickState,
  PickTaskSchema,
  PickWay,
  type Pick,
} from "../../../gen/f10/v1/day_pb";
import { TaskRefSchema } from "../../../gen/f10/v1/tasks_pb";
import { choices, composeNext, composeReport, initialTicks, tickKey } from "../pick";
import { caller } from "../session";
import { api } from "../store";
import { PickBody, PickLine, PickView } from "./Pick";

const roots: Element[] = [];

function mount(node: preact.ComponentChild) {
  const root = document.createElement("div");
  document.body.append(root);
  render(node, root);
  roots.push(root);
  return root;
}

const tick = () => new Promise((r) => setTimeout(r));

/** settle lets a page's read land and draw. */
const settle = async () => {
  await tick();
  await tick();
};

const offered = (id: string, title: string, o: MessageInitShape<typeof PickTaskSchema> = {}) =>
  create(PickTaskSchema, {
    task: create(TaskRefSchema, { id, title, url: `https://example.com/${id}` }),
    checkout: "/code/widgets",
    section: "near",
    why: `why ${title} is offered`,
    line: `- ${title} (${id})`,
    ...o,
  });

const widgets = create(PickProjectSchema, {
  name: "widgets",
  heading: "**widgets**",
  tasks: [
    offered("FT-9", "Put off on Friday", { ticked: true, fixed: true }),
    offered("FT-1", "Load the board at once", {
      pr: create(PrRefSchema, { number: 31, title: "Request for the board", url: "https://example.com/pull/31" }),
    }),
    offered("FT-3", "A home page per project", { section: "start" }),
    offered("FT-2", "Three quick repairs"),
  ],
});

const gadgets = create(PickProjectSchema, {
  name: "gadgets",
  heading: "**gadgets**",
  tasks: [offered("GA-1", "Rename the flag", { checkout: "/code/gadgets", section: "start" })],
});

const pick = (o: MessageInitShape<typeof PickSchema> = {}): Pick =>
  create(PickSchema, {
    id: "p1",
    state: PickState.OPEN,
    date: "2026-12-28",
    zone: "Europe/Berlin",
    report: "# Standup\n\nDone things.\n\n## Next\n<!-- next -->\n",
    projects: [widgets],
    waiting: true,
    ...o,
  });

const box = (root: Element, title: string) =>
  [...root.querySelectorAll<HTMLInputElement>("input[type=checkbox]")].find((b) => b.getAttribute("aria-label") === `Pick ${title}`)!;

const button = (root: Element, text: string) => [...root.querySelectorAll("button")].find((b) => b.textContent === text)!;

function set(el: HTMLInputElement, on: boolean) {
  el.checked = on;
  el.dispatchEvent(new Event("change", { bubbles: true }));
}

function type(el: HTMLTextAreaElement, value: string) {
  el.value = value;
  el.dispatchEvent(new Event("input", { bubbles: true }));
}

/** bare is the text a page shows outside the two reference components. */
function bare(root: Element): string {
  const copy = root.cloneNode(true) as Element;
  copy.querySelectorAll("[data-ref]").forEach((e) => e.remove());
  return copy.textContent ?? "";
}

afterEach(() => {
  for (const r of roots.splice(0)) render(null, r);
  vi.restoreAllMocks();
  document.body.innerHTML = "";
  caller.value = null;
});

describe("the pick's helpers", () => {
  it("start from the fixed ticks and the ones today's Day holds", () => {
    const p = pick({ projects: [create(PickProjectSchema, { ...widgets, tasks: [...widgets.tasks, offered("FT-5", "In the Day", { ticked: true })] })] });
    expect([...initialTicks(p)].sort()).toEqual([tickKey("widgets", "FT-5"), tickKey("widgets", "FT-9")].sort());
  });

  it("compose the Next section from the ticked lines in the offer's order", () => {
    const one = pick();
    const ticks = new Set([tickKey("widgets", "FT-2"), tickKey("widgets", "FT-1")]);
    // a fixed task is in whatever the ticks say, and one project needs no heading
    expect(composeNext(one, ticks)).toBe("- Put off on Friday (FT-9)\n- Load the board at once (FT-1)\n- Three quick repairs (FT-2)");
    expect(composeReport(one, ticks)).toBe(
      "# Standup\n\nDone things.\n\n## Next\n- Put off on Friday (FT-9)\n- Load the board at once (FT-1)\n- Three quick repairs (FT-2)\n",
    );
  });

  it("keep a dollar sign in a task's line as written", () => {
    const line = "- escape $& and $$HOME and cost $' in titles (FT-1)";
    const p = pick({ projects: [create(PickProjectSchema, { name: "w", tasks: [offered("FT-1", "One", { line })] })] });
    expect(composeReport(p, new Set([tickKey("w", "FT-1")]))).toBe(`# Standup\n\nDone things.\n\n## Next\n${line}\n`);
  });

  it("head each project's lines when the pick has several, and skip a project with none", () => {
    const two = pick({ projects: [widgets, gadgets] });
    expect(composeNext(two, new Set([tickKey("gadgets", "GA-1")]))).toBe(
      "**widgets**\n- Put off on Friday (FT-9)\n**gadgets**\n- Rename the flag (GA-1)",
    );
    const none = pick({ projects: [gadgets, create(PickProjectSchema, { ...widgets, name: "w", tasks: [offered("FT-1", "One")] })] });
    expect(composeNext(none, new Set([tickKey("w", "FT-1")]))).toBe("**widgets**\n- One (FT-1)");
    expect(choices(none, new Set([tickKey("w", "FT-1")]))).toEqual([{ project: "w", tasks: ["FT-1"] }]);
  });
});

describe("the pick's first step", () => {
  it("lists each project's tasks close to done, then the ones to start, in the offer's order", () => {
    const root = mount(<PickBody pick={pick({ projects: [widgets, gadgets] })} onAnswer={async () => {}} />);
    expect([...root.querySelectorAll("h3")].map((h) => h.textContent)).toEqual(["widgets", "gadgets"]);
    expect([...root.querySelectorAll(".pick-project")].map((s) => [...s.querySelectorAll("h4")].map((h) => h.textContent))).toEqual([
      ["Close to done", "To start"],
      ["To start"],
    ]);
    expect([...root.querySelectorAll(".pick-task .ref[data-ref=task] .ref-id")].map((e) => e.textContent)).toEqual([
      "FT-9",
      "FT-1",
      "FT-2",
      "FT-3",
      "GA-1",
    ]);
    expect(root.textContent).toContain("why Three quick repairs is offered");
    // a task opens its card in its own repo, and its request is named beside it
    const first = root.querySelectorAll(".pick-task")[1];
    expect(first.querySelector("a")!.getAttribute("href")).toBe(`/task?p=${encodeURIComponent("/code/widgets")}&t=FT-1`);
    expect(first.querySelector("[data-ref=pr]")!.textContent).toBe("Request for the boardPR #31");
  });

  it("draws one project with no heading, and no bare id or number", () => {
    const root = mount(<PickBody pick={pick()} onAnswer={async () => {}} />);
    expect(root.querySelector("h3")).toBeNull();
    const text = bare(root);
    expect(text).not.toMatch(/\b[A-Z]+-\d+\b/);
    expect(text).not.toMatch(/#\d+/);
  });

  it("gives a task put off to today no checkbox to clear", () => {
    const root = mount(<PickBody pick={pick()} onAnswer={async () => {}} />);
    expect(box(root, "Put off on Friday")).toBeUndefined();
    const fixed = root.querySelector(".pick-task")!;
    expect(fixed.querySelector(".pick-fixed")).not.toBeNull();
    expect(fixed.textContent).toContain("Put off to today, so it is next already.");
    expect(box(root, "Load the board at once").checked).toBe(false);
  });

  it("shows the offer with no controls to a caller who may not answer", () => {
    const root = mount(<PickBody pick={pick()} />);
    expect(box(root, "Load the board at once").disabled).toBe(true);
    expect(button(root, "Continue")).toBeUndefined();
    expect(root.textContent).toContain("cannot answer the pick");
  });
});

describe("the pick's second step", () => {
  it("fills the Next section from the ticks, and sends the ticks with the text as edited", async () => {
    const sent: unknown[] = [];
    const root = mount(
      <PickBody
        pick={pick()}
        onAnswer={async (picked, text) => {
          sent.push({ picked, text });
        }}
      />,
    );
    set(box(root, "Three quick repairs"), true);
    await tick();
    button(root, "Continue").click();
    await tick();

    const area = root.querySelector("textarea")!;
    expect(area.value).toBe("# Standup\n\nDone things.\n\n## Next\n- Put off on Friday (FT-9)\n- Three quick repairs (FT-2)\n");
    expect(root.querySelector(".prose")!.querySelectorAll("li").length).toBe(2);

    type(area, `${area.value}- and the release notes\n`);
    await tick();
    expect(root.querySelector(".prose")!.querySelectorAll("li").length).toBe(3);

    button(root, "Confirm").click();
    await tick();
    expect(sent).toEqual([
      {
        picked: [{ project: "widgets", tasks: ["FT-9", "FT-2"] }],
        text: "# Standup\n\nDone things.\n\n## Next\n- Put off on Friday (FT-9)\n- Three quick repairs (FT-2)\n- and the release notes\n",
      },
    ]);
  });

  it("keeps an edit through Back when the ticks stay, and writes the text again, after saying so, when they change", async () => {
    const root = mount(<PickBody pick={pick()} onAnswer={async () => {}} />);
    button(root, "Continue").click();
    await tick();
    type(root.querySelector("textarea")!, "my own words");
    await tick();

    button(root, "Back to the tasks").click();
    await tick();
    expect(root.querySelector(".pick-warn")).toBeNull();
    button(root, "Continue").click();
    await tick();
    expect(root.querySelector("textarea")!.value).toBe("my own words");

    button(root, "Back to the tasks").click();
    await tick();
    set(box(root, "Load the board at once"), true);
    await tick();
    expect(root.querySelector(".pick-warn")!.textContent).toContain("your edits to it are lost");
    button(root, "Continue").click();
    await tick();
    expect(root.querySelector("textarea")!.value).toContain("- Load the board at once (FT-1)");
  });

  it("leaves the text as typed and shows the error when the answer is refused", async () => {
    const root = mount(
      <PickBody
        pick={pick()}
        onAnswer={async () => {
          throw new Error("the daemon is not there");
        }}
      />,
    );
    button(root, "Continue").click();
    await tick();
    type(root.querySelector("textarea")!, "kept");
    await tick();
    button(root, "Confirm").click();
    await tick();
    expect(root.querySelector(".error")!.textContent).toContain("the daemon is not there");
    expect(root.querySelector("textarea")!.value).toBe("kept");
  });
});

const answered = (way: PickWay, o: MessageInitShape<typeof PickSchema> = {}) =>
  pick({
    state: PickState.ANSWERED,
    answer: create(PickAnswerSchema, {
      way,
      text: "# Standup\n\n## Next\n- Three quick repairs",
      at: timestampFromDate(new Date()),
      picked: [create(PickChoiceSchema, { project: "widgets", tasks: ["FT-2"] })],
    }),
    ...o,
  });

describe("a pick that is no longer open", () => {
  it("draws the chat's answer read-only", () => {
    const root = mount(<PickBody pick={answered(PickWay.CHAT)} onAnswer={async () => {}} />);
    expect(root.textContent).toContain("Answered in the chat");
    expect(root.querySelector("textarea")).toBeNull();
    expect(root.querySelector("input")).toBeNull();
    expect(root.querySelector(".prose li")!.textContent).toBe("Three quick repairs");
    expect(root.querySelector(".pick-warn")).toBeNull();
  });

  it("says the standup has the page's answer, and links the Day of each repo a tick went to", () => {
    const root = mount(<PickBody pick={answered(PickWay.PAGE)} onAnswer={async () => {}} />);
    expect(root.textContent).toContain("The standup has the answer");
    expect(root.querySelector(".pick-warn")).toBeNull();
    const day = root.querySelector("a.pick-day")!;
    expect(day.getAttribute("href")).toBe(`/day?p=${encodeURIComponent("/code/widgets")}&d=2026-12-28`);
    expect(day.textContent).toBe("The Day of widgets");
  });

  it("names a tick the Day did not take", () => {
    const p = answered(PickWay.PAGE);
    p.answer!.failed = ["widgets FT-2: the Day of 2026-12-28 is past"];
    expect(mount(<PickBody pick={p} />).querySelector(".error")!.textContent).toContain("the Day of 2026-12-28 is past");
  });

  it("says a cancelled pick was asked another way", () => {
    const root = mount(<PickBody pick={pick({ state: PickState.CANCELLED })} onAnswer={async () => {}} />);
    expect(root.textContent).toContain("the standup asked another way");
    expect(root.querySelector("button")).toBeNull();
  });
});

describe("nobody waiting", () => {
  it("is said before Confirm and after it, in place of the line that the standup has the answer", async () => {
    const open = mount(<PickBody pick={pick({ waiting: false })} onAnswer={async () => {}} />);
    expect(open.querySelector(".pick-warn")!.textContent).toContain("No standup is waiting on this page");
    button(open, "Continue").click();
    await tick();
    expect(open.querySelector(".pick-warn")!.textContent).toContain("An answer given here is kept");

    const done = mount(<PickBody pick={answered(PickWay.PAGE, { waiting: false })} onAnswer={async () => {}} />);
    expect(done.querySelector(".pick-warn")!.textContent).toContain("run /f10:standup again and it takes it");
    expect(done.textContent).not.toContain("The standup has the answer");
  });
});

describe("the pick's page", () => {
  it("reads the pick, sends the page's answer once, and draws the answer that stands when the chat was first", async () => {
    caller.value = create(CallerSchema, { local: true });
    vi.spyOn(api.day, "getPick").mockResolvedValue(create(GetPickResponseSchema, { pick: pick() }));
    const answer = vi.spyOn(api.day, "answerPick").mockResolvedValue({ pick: answered(PickWay.CHAT), won: false } as never);

    const root = mount(<PickView id="p1" />);
    await settle();
    expect(root.querySelector("h2, h1")?.textContent ?? root.textContent).toContain("Start the day · 2026-12-28");

    set(box(root, "Three quick repairs"), true);
    await tick();
    button(root, "Continue").click();
    await tick();
    button(root, "Confirm").click();
    await settle();

    expect(answer).toHaveBeenCalledTimes(1);
    expect(answer.mock.calls[0][0]).toMatchObject({
      id: "p1",
      way: PickWay.PAGE,
      picked: [{ project: "widgets", tasks: ["FT-9", "FT-2"] }],
    });
    expect(root.textContent).toContain("Answered in the chat");
    expect(root.querySelector("textarea")).toBeNull();
  });

  it("gives a caller who may not change the Day no way to answer", async () => {
    caller.value = create(CallerSchema, { procedures: ["/f10.v1.DayService/GetPick"] });
    vi.spyOn(api.day, "getPick").mockResolvedValue(create(GetPickResponseSchema, { pick: pick() }));
    const root = mount(<PickView id="p1" />);
    await settle();
    expect(button(root, "Continue")).toBeUndefined();
  });

  it("says so when no standup is asking", async () => {
    caller.value = create(CallerSchema, { local: true });
    vi.spyOn(api.day, "getPick").mockResolvedValue(create(GetPickResponseSchema, {}));
    const root = mount(<PickView id="" />);
    await settle();
    expect(root.textContent).toContain("No standup is asking what comes next");
  });
});

describe("the Day page's line", () => {
  it("links an open pick, and draws nothing with none open", async () => {
    caller.value = create(CallerSchema, { local: true });
    const get = vi.spyOn(api.day, "getPick").mockResolvedValue(create(GetPickResponseSchema, { pick: pick() }));
    const root = mount(<PickLine />);
    await settle();
    expect(root.querySelector("a")!.getAttribute("href")).toBe("/pick?id=p1");

    get.mockResolvedValue(create(GetPickResponseSchema, {}));
    const none = mount(<PickLine />);
    await settle();
    expect(none.textContent).toBe("");
  });
});
