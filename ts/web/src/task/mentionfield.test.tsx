import { create } from "@bufbuild/protobuf";
import { useState } from "preact/hooks";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { AskSchema } from "../../../gen/agents/v1/asks_pb";
import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import { DayTaskSchema } from "../../../gen/f10/v1/day_pb";
import { AskCard } from "../agents/AskCard";
import { SidePanel } from "../kit";
import { marked, mount, press, q, settled, unmountAll } from "../kit/testing";
import { type Draft, TaskEdit } from "../now/TaskEdit";
import { AskBox } from "../records/Asking";
import { caller } from "../session";
import { NewTask } from "../shell/NewTask";
import { api, setProject } from "../store";
import { MentionField } from "./MentionField";
import { MessageBox } from "./MessageBox";
import { NoteText } from "./NoteText";

const P = "/code/widgets";
const WAIT = { timeout: 4000 };
const url = "https://github.com/acme/widgets/issues/";
const ref = (id: string, title: string, at = url + id.replace(/\D/g, "")) => ({ id, title, url: at, apiUrl: "" });
type Reply = { tasks?: ReturnType<typeof ref>[]; unread?: string } | Error | Promise<unknown>;

let local: Record<string, Reply>;
let tracker: Record<string, Reply>;
let find: ReturnType<typeof vi.spyOn>;

beforeEach(() => {
  local = { side: { tasks: [ref("FT-12", "Side panel"), ref("FT-13", "Side [door]")] } };
  tracker = {};
  caller.value = create(CallerSchema, { local: true });
  setProject(P);
  find = vi.spyOn(api.tasks, "findTasks").mockImplementation((async (r: { query: string; tracker?: boolean }) => {
    const got = await ((r.tracker ? tracker : local)[r.query] ?? {});
    if (got instanceof Error) throw got;
    return { tasks: [], unread: "", tracker: "GitHub", ...(got as object) };
  }) as never) as never;
});

afterEach(() => {
  unmountAll();
  vi.restoreAllMocks();
  caller.value = null;
  setProject("");
  localStorage.clear();
  sessionStorage.clear();
});

type Box = HTMLInputElement | HTMLTextAreaElement;
const box = () => q<Box>("[data-here] textarea, [data-here] input");
const list = () => q(".f-mention");
const rows = () => [...document.querySelectorAll(".f-mention .opt")].map((r) => r.textContent);
/** What is found for "side". */
const SIDE = ["FT-12Side panel", "FT-13Side [door]", "Search GitHub too"];
const drawn = (want: string[]) => vi.waitFor(() => expect(rows()).toEqual(want), WAIT);
const asked = () => find.mock.calls.map(([r]: unknown[]) => (r as { query: string }).query + ((r as { tracker?: boolean }).tracker ? "*" : ""));

/** put is what is in a field after a key: text with | as the cursor. */
function put(el: Box, text: string, inputType = "insertText") {
  el.focus();
  const at = text.includes("|") ? text.indexOf("|") : text.length;
  el.value = text.replace("|", "");
  el.setSelectionRange(at, at);
  el.dispatchEvent(new InputEvent("input", { bubbles: true, inputType }));
}

/** drew waits for the page alone, so that a key comes before any answer. */
const drew = () => new Promise((r) => setTimeout(r));

const onSubmit = vi.fn();
let empty = () => {};
function Held({ multiline, to }: { multiline?: boolean; to?: "tracker" }) {
  const [text, setText] = useState("");
  empty = () => setText("");
  return (
    <form
      data-here
      onSubmit={(e) => {
        e.preventDefault();
        onSubmit(text);
      }}
    >
      <MentionField project={P} label="Text" multiline={multiline} to={to} value={text} onInput={setText} />
    </form>
  );
}
beforeEach(() => onSubmit.mockClear());

describe("a mention", () => {
  it("is picked with the arrows and Enter, and leaves the text around it", async () => {
    mount(<Held />);
    put(box(), "ask @side| about it");
    await drawn(SIDE);
    expect(document.getElementById(box().getAttribute("aria-activedescendant")!)?.textContent).toContain("FT-12");
    await press("ArrowDown");
    expect(marked()).toContain("FT-13");
    expect(await press("Enter")).toBe(true);
    expect(box().value).toBe("ask FT-13 about it");
    expect(box().selectionStart).toBe("ask FT-13".length);
    expect(list()).toBeNull();
    expect(onSubmit).not.toHaveBeenCalled();
  });

  it("starts on the first row each time", async () => {
    mount(<Held />);
    put(box(), "@side");
    await drawn(SIDE);
    await press("ArrowDown");
    await press("Enter");
    put(box(), "FT-13 @side");
    await drawn(SIDE);
    expect(marked()).toContain("FT-12");
  });

  it("is put in with Tab, with a space at the end of a line", async () => {
    mount(<Held multiline />);
    put(box(), "one @side|\ntwo");
    await drawn(SIDE);
    expect(await press("Tab")).toBe(true);
    expect(box().value).toBe("one FT-12 \ntwo");
  });

  it("leaves Tab alone with nothing marked", async () => {
    mount(<Held />);
    put(box(), "@zeppelin");
    await drawn(["Search GitHub"]);
    expect(await press("Tab")).toBe(false);
  });

  it("is picked with a press, and the field keeps the focus", async () => {
    mount(<Held />);
    put(box(), "@side");
    await drawn(SIDE);
    const row = q(".f-mention .opt");
    const down = new MouseEvent("mousedown", { bubbles: true, cancelable: true });
    row.dispatchEvent(down);
    expect(down.defaultPrevented).toBe(true);
    row.click();
    await settled();
    expect(box().value).toBe("FT-12 ");
    expect(document.activeElement).toBe(box());
  });

  it("is a link for the tracker, and never offers a task of this machine alone", async () => {
    local.side = { tasks: [ref("FT-T3", "Side note", ""), ref("FT-13", "Side [door]")] };
    local.pan = { tasks: [ref("FT-T4", "Pan", "")] };
    mount(<Held multiline to="tracker" />);
    put(box(), "@side");
    await drawn(["FT-13Side [door]", "Search GitHub too"]);
    await press("Enter");
    expect(box().value).toBe(`[FT-13: Side \\[door\\]](${url}13) `);
    // with only such a task, nothing matches and the tracker is asked
    put(box(), "@pan");
    await vi.waitFor(() => expect(asked()).toContain("pan*"), WAIT);
  });

  it("opens in no fenced code of a tracker's text, no paste and no undo", async () => {
    mount(<Held multiline to="tracker" />);
    put(box(), "```\n@side");
    put(box(), "@side", "insertFromPaste");
    put(box(), "@side", "historyUndo");
    await settled(200);
    expect(asked()).toEqual([]);
    expect(list()).toBeNull();
  });

  it("closes when the cursor goes, and when the field is left", async () => {
    mount(<Held />);
    put(box(), "ask @side");
    await drawn(SIDE);
    box().setSelectionRange(1, 1);
    box().dispatchEvent(new KeyboardEvent("keyup", { key: "Home", bubbles: true }));
    await settled();
    expect(list()).toBeNull();
    put(box(), "ask @side");
    await drawn(SIDE);
    box().blur();
    await settled();
    expect(list()).toBeNull();
  });

  it("closes alone with Escape, until another @", async () => {
    const onClose = vi.fn();
    mount(
      <SidePanel title="New task" open onClose={onClose}>
        <Held />
      </SidePanel>,
    );
    await settled();
    put(box(), "@side");
    await drawn(SIDE);
    await press("Escape");
    expect(list()).toBeNull();
    expect(q(".f-drawer")).not.toBeNull();
    expect(onClose).not.toHaveBeenCalled();
    expect(box().value).toBe("@side");
    put(box(), "@side p");
    await settled(200);
    expect(list()).toBeNull();
    put(box(), "@side p @side");
    await drawn(SIDE);
  });

  it("opens again in the next text, and over a text that was replaced", async () => {
    mount(<Held />);
    const shut = async () => {
      put(box(), "@side");
      await drawn(SIDE);
      await press("Escape");
      put(box(), "@side");
      await settled(200);
      expect(list()).toBeNull();
    };
    await shut();
    empty();
    await settled();
    put(box(), "@side");
    await drawn(SIDE);
    await shut();
    box().select();
    await press("@");
    put(box(), "@");
    put(box(), "@side");
    await drawn(SIDE);
  });

  it("opens again when typing goes on after a press outside", async () => {
    mount(<Held />);
    put(box(), "@side");
    await drawn(SIDE);
    document.body.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true, button: 0 }));
    box().blur();
    await settled();
    expect(list()).toBeNull();
    put(box(), "@side");
    await drawn(SIDE);
  });

  it("closes alone with Escape before the first answer", async () => {
    local.side = new Promise(() => {});
    const onClose = vi.fn();
    mount(
      <SidePanel title="New task" open onClose={onClose}>
        <Held />
      </SidePanel>,
    );
    await settled();
    put(box(), "@side");
    await settled(8);
    expect(list().hidden).toBe(true);
    await press("Escape");
    expect(list()).toBeNull();
    expect(onClose).not.toHaveBeenCalled();
    await press("Escape");
    expect(onClose).toHaveBeenCalled();
  });

  it("takes no key while a word is composed", async () => {
    mount(<Held />);
    put(box(), "@side");
    await drawn(SIDE);
    const e = new KeyboardEvent("keydown", { key: "Enter", isComposing: true, bubbles: true, cancelable: true });
    box().dispatchEvent(e);
    expect(e.defaultPrevented).toBe(false);
    expect(box().value).toBe("@side");
  });

  it("is off for a token that may not search", async () => {
    caller.value = create(CallerSchema, { token: "phone", scopes: ["read"], procedures: [] });
    mount(<Held />);
    put(box(), "@side");
    await settled(200);
    expect(asked()).toEqual([]);
    expect(box().getAttribute("aria-autocomplete")).toBeNull();
  });
});

describe("Enter", () => {
  it("is the field's own when no task matches", async () => {
    mount(<Held />);
    put(box(), "@zeppelin");
    await drawn(["Search GitHub"]);
    expect(marked()).toBe("");
    expect(await press("Enter")).toBe(false);
    // the arrows still reach the tracker
    await press("ArrowDown");
    expect(marked()).toContain("Search GitHub");
  });

  it("is the field's own when the tracker failed", async () => {
    tracker.zeppelin = new Error("rate limited");
    mount(<Held />);
    put(box(), "@zeppelin");
    await drawn(["Search GitHub again"]);
    expect(await press("Enter")).toBe(false);
  });

  it("waits for this machine's answer, then puts the task in", async () => {
    let answer!: (r: unknown) => void;
    local.side = new Promise((r) => (answer = r));
    mount(<Held />);
    put(box(), "ask @side");
    await drew();
    expect(await press("Enter")).toBe(true);
    expect(onSubmit).not.toHaveBeenCalled();
    answer({ tasks: [ref("FT-12", "Side panel")] });
    await vi.waitFor(() => expect(box().value).toBe("ask FT-12 "), WAIT);
    expect(onSubmit).not.toHaveBeenCalled();
  });

  it("waits, then sends when nothing matched", async () => {
    mount(<Held />);
    put(box(), "ask @zeppelin");
    await drew();
    expect(await press("Enter")).toBe(true);
    await vi.waitFor(() => expect(onSubmit).toHaveBeenCalledWith("ask @zeppelin"), WAIT);
    expect(onSubmit).toHaveBeenCalledTimes(1);
    expect(asked()).toEqual(["zeppelin"]);
  });

  it("waits, then breaks the line of a longer field", async () => {
    mount(<Held multiline />);
    put(box(), "ask @zeppelin|\nend");
    await drew();
    expect(await press("Enter")).toBe(true);
    await vi.waitFor(() => expect(box().value).toBe("ask @zeppelin\n\nend"), WAIT);
    expect(box().selectionStart).toBe("ask @zeppelin\n".length);
  });

  it("breaks the line before what is typed during the wait", async () => {
    let answer!: (r: unknown) => void;
    local.side = new Promise((r) => (answer = r));
    mount(<Held multiline />);
    put(box(), "ask @side");
    await drew();
    await press("Enter");
    expect(await press("n")).toBe(false);
    expect(box().value).toBe("ask @side\n");
    answer({ tasks: [ref("FT-12", "Side panel")] });
    await settled();
    expect(box().value).toBe("ask @side\n");
  });

  it("is dropped in a one-line field when more is typed during the wait", async () => {
    let answer!: (r: unknown) => void;
    local.side = new Promise((r) => (answer = r));
    mount(<Held />);
    put(box(), "@side");
    await drew();
    await press("Enter");
    put(box(), "@side d");
    answer({ tasks: [ref("FT-12", "Side panel")] });
    await settled(200);
    expect(onSubmit).not.toHaveBeenCalled();
    expect(box().value).toBe("@side d");
  });

  it("reads a full id, never a longer one in its place", async () => {
    let answer!: (r: unknown) => void;
    local["FT-99"] = { tasks: [ref("FT-990", "Other")], unread: "FT-99" };
    tracker["FT-99"] = new Promise((r) => (answer = r));
    mount(<Held />);
    put(box(), "@FT-99");
    await drawn(["Read FT-99 from GitHub", "FT-990Other"]);
    expect(await press("Enter")).toBe(true);
    await drawn(["Reading FT-99 from GitHub…", "FT-990Other"]);
    expect(await press("Enter")).toBe(true);
    expect(box().value).toBe("@FT-99");
    answer({ tasks: [ref("FT-99", "Mine"), ref("FT-990", "Other")] });
    await drawn(["FT-99Mine", "FT-990Other"]);
    await press("Enter");
    expect(box().value).toBe("FT-99 ");
  });

  it("is the field's own when a full id does not exist", async () => {
    local["FT-99"] = { tasks: [ref("FT-990", "Other")], unread: "FT-99" };
    tracker["FT-99"] = { tasks: [ref("FT-990", "Other")] };
    mount(<Held />);
    put(box(), "@FT-99");
    await drawn(["Read FT-99 from GitHub", "FT-990Other"]);
    await press("Enter");
    await drawn(["No task FT-99 in GitHub", "FT-990Other"]);
    expect(await press("Enter")).toBe(false);
  });
});

describe("the fields that take one", () => {
  const mention = async (el: Box) => {
    put(el, "after @side");
    await drawn(SIDE);
    await press("Enter");
  };
  const submit = async () => {
    (document.activeElement as Box).form!.requestSubmit();
    await settled();
  };

  it.each([true, false])("a message, with several lines: %s", async (multiline) => {
    const send = vi.fn(async () => "Sent.");
    const Page = () => {
      const [text, setText] = useState("");
      return <MessageBox label="Message" placeholder="" project={P} value={text} onInput={setText} multiline={multiline} send={send} />;
    };
    mount(<Page />);
    await mention(q<Box>(".f-send textarea, .f-send input"));
    await submit();
    expect(send).toHaveBeenCalledWith("after FT-12 ");
  });

  it("the text of a new task", async () => {
    const made = vi.spyOn(api.tasks, "createTask").mockResolvedValue({ task: ref("FT-20", "New"), printed: "" } as never);
    mount(<NewTask project={P} />);
    put(q<Box>("input"), "@side");
    await settled(200);
    expect(list()).toBeNull();
    await mention(q<Box>("textarea"));
    await submit();
    expect(made.mock.calls[0][0]).toMatchObject({ title: "@side", body: `after [FT-12: Side panel](${url}12) ` });
  });

  it("an answer to a question", async () => {
    const answer = vi.spyOn(api.asks, "answerAsk").mockResolvedValue({ delivered: true } as never);
    const ask = create(AskSchema, { id: "a", agent: "one", text: "Which?", labels: { main: P }, questions: [{ n: 1, text: "Which?", options: [] }] });
    vi.spyOn(api.asks, "listAsks").mockResolvedValue({ open: [ask], answered: [] } as never);
    vi.spyOn(api.runs, "getRunStatus").mockResolvedValue({ runs: [] } as never);
    mount(<AskCard ask={ask} />);
    await mention(q<Box>("textarea"));
    await submit();
    expect(JSON.stringify(answer.mock.calls[0][0])).toContain("after FT-12");
    expect(find.mock.calls[0][0]).toMatchObject({ project: P });
  });

  it("a question about an explain", async () => {
    const asks = vi.spyOn(api.explains, "askExplain").mockResolvedValue({} as never);
    const Page = () => {
      const [text, setText] = useState("");
      return <AskBox n={0} ask={{ project: P, name: "x", runs: { runs: [], again: async () => {} } as never, typed: { 0: text }, type: (_n, t) => setText(t) }} />;
    };
    mount(<Page />);
    await mention(q<Box>(".f-send input"));
    await submit();
    expect(asks.mock.calls[0][0]).toMatchObject({ question: "after FT-12" });
  });

  it("a note, which is saved once the field is left", async () => {
    const note = vi.fn();
    const none = () => {};
    const Page = () => {
      const [draft, setDraft] = useState<Draft>({});
      return (
        <TaskEdit
          project={P}
          task={create(DayTaskSchema, { task: ref("FT-1", "One") })}
          order={["FT-1"]}
          groups={[]}
          draft={draft}
          patch={(d) => setDraft((was) => ({ ...was, ...d }))}
          edits={{ up: none, down: none, group: none, note, remove: none } as never}
          busy={() => false}
          onClose={none}
        />
      );
    };
    mount(<Page />);
    await mention(q<Box>(".f-edit textarea"));
    expect(note).not.toHaveBeenCalled();
    q<Box>(".f-edit textarea").blur();
    await settled();
    expect(note).toHaveBeenCalledWith("after FT-12");
  });
});

it("links the ids of its own kind in a note", () => {
  const root = mount(<NoteText project={P} own="FT-1" text="After FT-92 and FT-T93, in UTF-8 for AB-2" />);
  expect([...root.querySelectorAll("a")].map((a) => a.textContent)).toEqual(["FT-92", "FT-T93"]);
  expect(root.textContent).toBe("After FT-92 and FT-T93, in UTF-8 for AB-2");
});

it("keeps an address whole in a note, and links it where asked", () => {
  const text = "See https://a.example/x/FT-12 before FT-92";
  const links = (addresses: boolean) => [...mount(<NoteText project={P} own="FT-1" text={text} addresses={addresses} />).querySelectorAll("a")].map((a) => a.getAttribute("href"));
  expect(links(false)).toHaveLength(1);
  expect(links(true)[0]).toBe("https://a.example/x/FT-12");
  expect(links(true)).toHaveLength(2);
});
