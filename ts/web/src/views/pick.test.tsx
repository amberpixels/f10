import { Code, ConnectError } from "@connectrpc/connect";
import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { render } from "preact";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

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
import { StandupPick } from "../task/StandupPick";
import { leave, leaving } from "../unsent";
import { known, knowing } from "../testing";
import { PickLine, PickView } from "./Pick";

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

const warning = (root: Element) => root.querySelector(".f-notice .f-warn")!.closest(".f-notice")!.textContent;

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

afterEach(async () => {
  for (const r of roots.splice(0)) render(null, r);
  // an effect left on the fake clock would keep every later one from running
  if (vi.isFakeTimers()) await vi.advanceTimersByTimeAsync(200);
  vi.useRealTimers();
  vi.restoreAllMocks();
  document.body.innerHTML = "";
  leaving.value = "";
  history.replaceState(null, "", "/");
  caller.value = null;
});

beforeEach(() => knowing(known("widgets"), known("gadgets")));

describe("the pick's helpers", () => {
  it("start from the fixed ticks and the ones Now holds", () => {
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
    const root = mount(<StandupPick pick={pick({ projects: [widgets, gadgets] })} onAnswer={async () => {}} />);
    expect([...root.querySelectorAll("h3")].map((h) => h.textContent)).toEqual(["widgets", "gadgets"]);
    expect([...root.querySelectorAll(".f-offers")].map((s) => [...s.querySelectorAll("h4")].map((h) => h.textContent))).toEqual([
      ["Close to done", "To start"],
      ["To start"],
    ]);
    expect([...root.querySelectorAll(".f-offer [data-ref=task] .f-id")].map((e) => e.textContent)).toEqual([
      "FT-9",
      "FT-1",
      "FT-2",
      "FT-3",
      "GA-1",
    ]);
    expect(root.textContent).toContain("why Three quick repairs is offered");
    // a task opens its card in its own repo, and its request is named beside it
    const first = root.querySelectorAll(".f-offer")[1];
    expect(first.querySelector("a")!.getAttribute("href")).toBe("/widgets/tasks/FT-1");
    expect(first.querySelector("[data-ref=pr]")!.textContent).toBe("PR #31");
  });

  it("draws one project with no heading, and no bare id or number", () => {
    const root = mount(<StandupPick pick={pick()} onAnswer={async () => {}} />);
    expect(root.querySelector(".project")).toBeNull();
    expect([...root.querySelectorAll("h3")].map((h) => h.textContent)).toEqual(["Close to done", "To start"]);
    const text = bare(root);
    expect(text).not.toMatch(/\b[A-Z]+-\d+\b/);
    expect(text).not.toMatch(/#\d+/);
  });

  it("gives a task that is in Now for certain a tick nobody can clear", () => {
    const root = mount(<StandupPick pick={pick()} onAnswer={async () => {}} />);
    expect(box(root, "Put off on Friday").checked).toBe(true);
    expect(box(root, "Put off on Friday").disabled).toBe(true);
    const fixed = root.querySelector(".f-offer")!;
    expect(fixed.textContent).toContain("In Now already.");
    expect(box(root, "Load the board at once").checked).toBe(false);
  });

  it("shows the offer with no controls to a caller who may not answer", () => {
    const planned = create(PickProjectSchema, { ...widgets, tasks: [...widgets.tasks, offered("FT-5", "In the Day", { ticked: true })] });
    const root = mount(<StandupPick pick={pick({ projects: [planned] })} />);
    expect(root.querySelector("input, button")).toBeNull();
    expect(root.textContent).toContain("In Now already. why In the Day is offered");
    expect(button(root, "Write the report")).toBeUndefined();
  });
});

describe("the pick's second step", () => {
  it("fills the Next section from the ticks, and sends the ticks with the text as edited", async () => {
    const sent: unknown[] = [];
    const root = mount(
      <StandupPick
        pick={pick()}
        onAnswer={async (picked, text) => {
          sent.push({ picked, text });
        }}
      />,
    );
    set(box(root, "Three quick repairs"), true);
    await tick();
    button(root, "Write the report").click();
    await tick();

    const area = root.querySelector("textarea")!;
    expect(area.value).toBe("# Standup\n\nDone things.\n\n## Next\n- Put off on Friday (FT-9)\n- Three quick repairs (FT-2)\n");
    expect(root.querySelector(".f-doc")!.querySelectorAll("li").length).toBe(2);

    type(area, `${area.value}- and the release notes\n`);
    await tick();
    expect(root.querySelector(".f-doc")!.querySelectorAll("li").length).toBe(3);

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
    const root = mount(<StandupPick pick={pick()} onAnswer={async () => {}} />);
    button(root, "Write the report").click();
    await tick();
    type(root.querySelector("textarea")!, "my own words");
    await tick();

    button(root, "Back to the tasks").click();
    await tick();
    expect(root.querySelector(".f-notice .f-warn")).toBeNull();
    button(root, "Write the report").click();
    await tick();
    expect(root.querySelector("textarea")!.value).toBe("my own words");

    button(root, "Back to the tasks").click();
    await tick();
    set(box(root, "Load the board at once"), true);
    await tick();
    expect(warning(root)).toContain("your edits to it are lost");
    button(root, "Write the report").click();
    await tick();
    expect(root.querySelector("textarea")!.value).toContain("- Load the board at once (FT-1)");
  });

  it("leaves the text as typed and shows the error when the answer is refused", async () => {
    const root = mount(
      <StandupPick
        pick={pick()}
        onAnswer={async () => {
          throw new Error("the daemon is not there");
        }}
      />,
    );
    button(root, "Write the report").click();
    await tick();
    type(root.querySelector("textarea")!, "kept");
    await tick();
    button(root, "Confirm").click();
    await tick();
    expect(root.querySelector("[role=alert]")!.textContent).toContain("the daemon is not there");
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
    const root = mount(<StandupPick pick={answered(PickWay.CHAT)} onAnswer={async () => {}} />);
    expect(root.textContent).toContain("Answered in the chat");
    expect(root.querySelector("textarea")).toBeNull();
    expect(root.querySelector("input")).toBeNull();
    expect(root.querySelector(".f-doc li")!.textContent).toBe("Three quick repairs");
    expect(root.querySelector(".f-notice .f-warn")).toBeNull();
  });

  it("says the standup has the page's answer, and links the page of each repo a tick went to", () => {
    const root = mount(<StandupPick pick={answered(PickWay.PAGE)} onAnswer={async () => {}} />);
    expect(root.textContent).toContain("The standup has the answer");
    expect(root.querySelector(".f-notice .f-warn")).toBeNull();
    const day = root.querySelector(".days a")!;
    expect(day.getAttribute("href")).toBe("/widgets/home");
    expect(day.textContent).toBe("Now in widgets");
  });

  it("names a tick the Day did not take", () => {
    const p = answered(PickWay.PAGE);
    p.answer!.failed = ["widgets FT-2: the Day of 2026-12-28 is past"];
    expect(mount(<StandupPick pick={p} />).querySelector("[role=alert]")!.textContent).toContain("the Day of 2026-12-28 is past");
  });

  it("says a cancelled pick was asked another way", () => {
    const root = mount(<StandupPick pick={pick({ state: PickState.CANCELLED })} onAnswer={async () => {}} />);
    expect(root.textContent).toContain("the standup asked another way");
    expect(root.querySelector("button")).toBeNull();
  });
});

describe("a text being edited", () => {
  const send = async () => {};
  const editing = async () => {
    const root = document.createElement("div");
    document.body.append(root);
    roots.push(root);
    const show = async (p: Pick, gone = false) => {
      render(<StandupPick pick={p} gone={gone} onAnswer={send} />, root);
      await settle();
    };
    await show(pick());
    button(root, "Write the report").click();
    await settle();
    type(root.querySelector("textarea")!, "my own words");
    await settle();
    return { root, show };
  };

  it("is kept to copy when the pick ends without it, however it ends", async () => {
    const { root, show } = await editing();
    for (const [p, gone] of [
      [answered(PickWay.CHAT), false],
      [pick({ state: PickState.CANCELLED }), false],
      [pick(), true],
    ] as const) {
      await show(p, gone);
      expect(root.textContent).toContain("your text was not sent");
      expect(root.querySelector("pre")!.textContent).toBe("my own words");
      expect(root.querySelector("textarea")).toBeNull();
    }
    expect(root.textContent).toContain("This pick is gone");
  });

  it("is not called unsent when it is the answer", async () => {
    const { root, show } = await editing();
    const own = answered(PickWay.PAGE);
    own.answer!.text = "my own words";
    await show(own);
    expect(root.textContent).toContain("Answered on this page");
    expect(root.textContent).not.toContain("was not sent");
  });

  it("is asked about before a move loses it, and only while it is unsent", async () => {
    const { show } = await editing();
    leave("/notifications");
    expect(leaving.value).toBe("/notifications");
    leaving.value = "";
    await show(answered(PickWay.CHAT));
    leave("/notifications");
    expect(leaving.value).toBe("");
  });

  it("is not there for ticks alone", async () => {
    const root = mount(<StandupPick pick={pick()} onAnswer={send} />);
    set(box(root, "Three quick repairs"), true);
    await settle();
    button(root, "Write the report").click();
    await settle();
    leave("/notifications");
    expect(leaving.value).toBe("");
  });
});

describe("moving between the steps", () => {
  it("puts the focus on the step that opened", async () => {
    const root = mount(<StandupPick pick={pick()} onAnswer={async () => {}} />);
    await settle();
    expect(document.activeElement).toBe(document.body);
    button(root, "Write the report").click();
    await settle();
    expect(document.activeElement!.textContent).toBe("The report");
    button(root, "Back to the tasks").click();
    await settle();
    expect(document.activeElement!.textContent).toBe("What comes next");
  });
});

describe("nobody waiting", () => {
  it("is said before Confirm and after it, in place of the line that the standup has the answer", async () => {
    const open = mount(<StandupPick pick={pick({ waiting: false })} onAnswer={async () => {}} />);
    expect(warning(open)).toContain("No standup is waiting on this page");
    button(open, "Write the report").click();
    await tick();
    expect(warning(open)).toContain("An answer given here is kept");

    const done = mount(<StandupPick pick={answered(PickWay.PAGE, { waiting: false })} onAnswer={async () => {}} />);
    expect(warning(done)).toContain("run /f10:standup again and it takes it");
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
    expect(root.querySelector("h1")!.textContent).toBe("Standup");
    expect(root.textContent).toContain("Monday, 28 December");

    set(box(root, "Three quick repairs"), true);
    await tick();
    button(root, "Write the report").click();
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
    expect(button(root, "Write the report")).toBeUndefined();
  });

  it("says so when no standup is asking", async () => {
    caller.value = create(CallerSchema, { local: true });
    vi.spyOn(api.day, "getPick").mockResolvedValue(create(GetPickResponseSchema, {}));
    const root = mount(<PickView id="" />);
    await settle();
    expect(root.textContent).toContain("No standup is asking what comes next");
  });
});

describe("following one pick", () => {
  const visit = (id = "") => {
    vi.useFakeTimers();
    caller.value = create(CallerSchema, { local: true });
    const root = mount(<PickView id={id} />);
    const wait = async (ms = 0) => {
      await vi.advanceTimersByTimeAsync(ms);
      await vi.advanceTimersByTimeAsync(20);
    };
    return { root, wait };
  };
  const reply = (p?: Pick) => create(GetPickResponseSchema, { pick: p });

  it("keeps to the pick it opened with, and offers a newer one as a link once that is closed", async () => {
    let first = pick();
    let newest: Pick | undefined = first;
    vi.spyOn(api.day, "getPick").mockImplementation((async (r: { id?: string }) => reply(r.id ? first : newest)) as never);
    const { root, wait } = visit();
    await wait();
    newest = pick({ id: "p2", report: "another" });
    await wait(5000);
    expect(root.querySelector('a[href="/pick/p2"]')).toBeNull();
    expect(root.textContent).toContain("Three quick repairs");

    first = answered(PickWay.CHAT);
    await wait(5000);
    expect(root.textContent).toContain("Answered in the chat");
    expect(root.querySelector('a[href="/pick/p2"]')).not.toBeNull();

    newest = undefined;
    await wait(5000);
    expect(root.querySelector('a[href="/pick/p2"]')).toBeNull();
    expect(root.textContent).not.toContain("No standup is asking");
  });

  it("does not open again on a read that began before the answer", async () => {
    let late: (v: unknown) => void = () => {};
    const get = vi.spyOn(api.day, "getPick").mockResolvedValue(reply(answered(PickWay.CHAT)));
    get.mockResolvedValueOnce(reply(pick()));
    get.mockReturnValueOnce(new Promise((r) => (late = r)) as never);
    const { root, wait } = visit("p1");
    await wait();
    await wait(5000);
    await wait(5000);
    expect(root.textContent).toContain("Answered in the chat");
    late(reply(pick()));
    await wait();
    expect(root.textContent).toContain("Answered in the chat");
  });
});

describe("a pick that cannot be read", () => {
  const poll = () => vi.advanceTimersByTimeAsync(5020);
  const open = (id: string) => {
    vi.useFakeTimers();
    caller.value = create(CallerSchema, { local: true });
    return mount(<PickView id={id} />);
  };

  it("keeps the pick as last read under the error, until a read works again", async () => {
    const get = vi.spyOn(api.day, "getPick").mockResolvedValue(create(GetPickResponseSchema, { pick: pick() }));
    const root = open("p1");
    await vi.advanceTimersByTimeAsync(20);
    get.mockRejectedValueOnce(new ConnectError("no route", Code.Unavailable));
    await poll();
    expect(root.querySelector("[role=alert]")!.textContent).toContain("no route");
    expect(root.textContent).toContain("Three quick repairs");
    await poll();
    expect(root.querySelector("[role=alert]")).toBeNull();
  });

  it("says a pick is gone, at once or while it is open on the page", async () => {
    const lost = new ConnectError("no pick p1", Code.NotFound);
    const get = vi.spyOn(api.day, "getPick").mockRejectedValue(lost);
    const root = open("p1");
    await vi.advanceTimersByTimeAsync(20);
    expect(root.textContent).toContain("This pick is gone");
    expect(root.querySelector("[role=alert]")).toBeNull();

    get.mockResolvedValueOnce(create(GetPickResponseSchema, { pick: pick() }));
    await poll();
    expect(root.textContent).toContain("Three quick repairs");
    await poll();
    expect(root.textContent).toContain("This pick is gone");
    expect(button(root, "Write the report")).toBeUndefined();
  });

  it("starts over at another pick's address", async () => {
    vi.spyOn(api.day, "getPick").mockImplementation((async (r: { id?: string }) =>
      create(GetPickResponseSchema, { pick: pick(r.id === "p2" ? { id: "p2", projects: [gadgets] } : {}) })) as never);
    const root = open("p1");
    await vi.advanceTimersByTimeAsync(20);
    render(<PickView id="p2" />, root);
    await vi.advanceTimersByTimeAsync(20);
    expect(root.textContent).toContain("Rename the flag");
    expect(root.textContent).not.toContain("Three quick repairs");
  });
});

describe("the Day page's line", () => {
  it("links an open pick, and draws nothing with none open", async () => {
    caller.value = create(CallerSchema, { local: true });
    const get = vi.spyOn(api.day, "getPick").mockResolvedValue(create(GetPickResponseSchema, { pick: pick() }));
    const root = mount(<PickLine />);
    // the read, the render and its effects take longer on a busy machine
    await vi.waitFor(() => expect(root.querySelector("a")?.getAttribute("href")).toBe("/pick/p1"));

    get.mockResolvedValue(create(GetPickResponseSchema, {}));
    const none = mount(<PickLine />);
    await settle();
    expect(none.textContent).toBe("");
  });
});
