import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { ConnectError } from "@connectrpc/connect";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { ArtifactKind, TaskCardSchema } from "../../../gen/f10/v1/artifacts_pb";
import { type FeedRowSchema, BoardSchema } from "../../../gen/f10/v1/board_pb";
import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import { EventSchema } from "../../../gen/f10/v1/events_pb";
import { type ExplainRun, ExplainRunSchema, ExplainState } from "../../../gen/f10/v1/explains_pb";
import { GetRecordResponseSchema, RecordKind, RecordSchema } from "../../../gen/f10/v1/records_pb";
import { P as PROC } from "../api";
import { mount, press, q, settled, type, unmountAll } from "../kit/testing";
import { shownRuns } from "../records/runs";
import { navigate, route } from "../router";
import { caller } from "../session";
import { useShortcuts } from "../shell/keys";
import { address, api, onEvent, setProject } from "../store";
import { known, knowing } from "../testing";
import { ArtifactView } from "./Artifact";
import { Changes } from "./Board";
import { ExplainView, readingWay } from "./Explain";
import { RecordsView } from "./Records";
import { TaskView } from "./Task";

const P = "/code/widgets";

beforeEach(() => knowing(known("widgets"), known("gadgets")));
const { RUNNING, DONE, FAILED, STOPPED, INTERRUPTED } = ExplainState;

const run = (o: MessageInitShape<typeof ExplainRunSchema> = {}) =>
  create(ExplainRunSchema, { id: "r1", subject: "grace period", state: RUNNING, started: timestampFromDate(new Date()), ...o });

const button = (text: string) => [...document.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent === text)!;
const click = async (text: string) => {
  button(text).click();
  await settled();
};
const page = () => document.body.textContent;

/** The daemon's runs, as every list of them answers. */
let runs: ExplainRun[] = [];
let beats: MessageInitShape<typeof GetRecordResponseSchema>["beats"];

/** View is the page the address names, as the shell draws it. */
function View() {
  useShortcuts();
  const { place } = address.value;
  return <ExplainView project={P} name={place.page === "explain" ? place.name : ""} run={place.page === "run" ? place.run : ""} />;
}

const moved = async () => {
  onEvent(create(EventSchema, { kind: "explain_changed" }));
  await settled(1100);
};

beforeEach(() => {
  caller.value = create(CallerSchema, { local: true });
  setProject(P);
  readingWay.set("whole");
  Element.prototype.scrollIntoView = vi.fn();
  runs = [];
  beats = [{ text: "one" }, { text: "two" }];
  vi.spyOn(api.explains, "listExplainRuns").mockImplementation((async (r: { run?: string }) => ({
    runs: r.run ? runs.filter((x) => x.id === r.run) : runs,
  })) as never);
  vi.spyOn(api.explains, "startExplain").mockResolvedValue({ run: run() } as never);
  vi.spyOn(api.explains, "stopExplain").mockImplementation((async () => {
    runs = runs.map((r) => ({ ...r, state: STOPPED }));
    return {};
  }) as never);
  vi.spyOn(api.records, "listRecords").mockResolvedValue({ records: [], total: 0 } as never);
  vi.spyOn(api.records, "getRecord").mockImplementation((async () =>
    create(GetRecordResponseSchema, { record: { kind: RecordKind.EXPLAIN, name: "n", subject: "grace period" }, beats })) as never);
});

afterEach(() => {
  unmountAll();
  vi.restoreAllMocks();
  localStorage.clear();
});

describe("starting an explain", () => {
  it("takes anything on the Explains page, with what the person wants to know, and opens the run", async () => {
    navigate(`/widgets/records/explains`);
    mount(<RecordsView project={P} kind={RecordKind.EXPLAIN} query="" />);
    await settled();
    const [what, asked] = document.querySelectorAll<HTMLInputElement>(".f-explain-form input");
    await type(what, " grace period ");
    await type(asked, "is it a delay?");
    await click("Explain");
    expect(api.explains.startExplain).toHaveBeenCalledWith({
      project: P,
      subject: { case: "text", value: "grace period" },
      asked: "is it a delay?",
      again: false,
    });
    expect(route.value.path).toBe("/widgets/records/explains/run/r1");
  });

  it("keeps what was typed when the start is refused", async () => {
    vi.spyOn(api.explains, "startExplain").mockRejectedValue(new ConnectError("2 explains run at once on this machine"));
    mount(<RecordsView project={P} kind={RecordKind.EXPLAIN} query="" />);
    await settled();
    await type(q<HTMLInputElement>(".f-explain-form input"), "stack");
    await click("Explain");
    expect(q("[role=alert]").textContent).toContain("2 explains run at once");
    expect(q<HTMLInputElement>(".f-explain-form input").value).toBe("stack");
  });

  it("offers a saved explain that still holds first, and explains again when asked", async () => {
    const start = vi.spyOn(api.explains, "startExplain").mockResolvedValueOnce({
      current: create(RecordSchema, { name: "old", written: timestampFromDate(new Date()) }),
    } as never);
    mount(<RecordsView project={P} kind={RecordKind.EXPLAIN} query="" />);
    await settled();
    await type(q<HTMLInputElement>(".f-explain-form input"), "stack");
    await click("Explain");
    expect(page()).toContain("It was explained just now, and nothing has changed since.");
    expect(q(".f-notice a").getAttribute("href")).toBe("/widgets/records/explains/old");
    await click("Explain it again");
    expect(start).toHaveBeenLastCalledWith(expect.objectContaining({ again: true, subject: { case: "text", value: "stack" } }));
  });

  it("starts from a task's file and from a request no task holds", async () => {
    vi.spyOn(api.artifacts, "getArtifact").mockResolvedValue({
      artifact: { contentType: "text/markdown", title: "Plan" },
      content: new TextEncoder().encode("# Plan"),
    } as never);
    mount(<ArtifactView root={P} task="FT-1" kind="plan" name="FT-1" />);
    await settled();
    await click("Explain this");
    expect(api.explains.startExplain).toHaveBeenLastCalledWith(
      expect.objectContaining({ subject: { case: "file", value: { task: "FT-1", kind: ArtifactKind.PLAN, name: "FT-1" } } }),
    );
    unmountAll();

    const row = (o: MessageInitShape<typeof FeedRowSchema>) => ({ mine: true, group: "started", ...o });
    const board = create(BoardSchema, {
      readerKnown: true,
      feed: {
        rows: [
          row({ key: "a", pr: { number: 12, title: "Bump deps" } }),
          row({ key: "b", task: { ref: { id: "FT-1", title: "A task" } }, pr: { number: 13 } }),
        ],
      },
    });
    mount(<Changes board={board} project={P} />);
    const keys = [...document.querySelectorAll<HTMLButtonElement>(".f-change button")];
    expect(keys.map((k) => k.getAttribute("aria-label"))).toEqual(["Explain PR #12"]);
    keys[0].click();
    await settled();
    expect(api.explains.startExplain).toHaveBeenLastCalledWith(expect.objectContaining({ subject: { case: "request", value: 12 } }));
  });

  it("starts from a task with no explain yet, and an earlier request of it", async () => {
    vi.spyOn(api.artifacts, "getTaskCard").mockResolvedValue({
      card: create(TaskCardSchema, { task: { id: "FT-1" }, pr: { number: 9, state: "open" }, earlierPrs: [{ number: 7, state: "merged" }] }),
    } as never);
    mount(<TaskView root={P} task="FT-1" />);
    await settled();
    expect([...document.querySelectorAll("[aria-label^='Explain PR']")].map((b) => b.getAttribute("aria-label"))).toEqual(["Explain PR #7"]);
    await click("Explain this");
    expect(api.explains.startExplain).toHaveBeenLastCalledWith(expect.objectContaining({ subject: { case: "task", value: "FT-1" } }));
  });

  it("shows no key to a token that may only read", async () => {
    caller.value = create(CallerSchema, { procedures: [PROC.listRecords, PROC.getRecord, PROC.explainRuns] });
    runs = [run()];
    mount(<RecordsView project={P} kind={RecordKind.EXPLAIN} query="" />);
    await settled();
    expect(document.querySelector(".f-explain-form")).toBeNull();
    expect(q("[data-run]").textContent).toContain("Running since");
    unmountAll();
    navigate(`/widgets/records/explains/n`);
    mount(<View />);
    await settled();
    expect(button("Ask about this")).toBeUndefined();
    expect(document.querySelector(".f-ask")).toBeNull();
  });
});

describe("a run's page", () => {
  it("says since when it runs, and becomes the record once another device sees it end", async () => {
    runs = [run()];
    navigate(`/widgets/records/explains/run/r1`);
    mount(<View />);
    await settled();
    expect(page()).toMatch(/Running since \d\d:\d\d/);
    const entries = history.length;
    runs = [run({ state: DONE, record: "n" })];
    await moved();
    expect(route.value.path).toBe("/widgets/records/explains/n");
    expect(history.length).toBe(entries);
    expect(page()).toContain("two");
  });

  it("stops one, and leaving stops nothing", async () => {
    runs = [run()];
    navigate(`/widgets/records/explains/run/r1`);
    mount(<View />);
    await settled();
    unmountAll();
    expect(api.explains.stopExplain).not.toHaveBeenCalled();
    mount(<View />);
    await settled();
    await click("Stop");
    expect(api.explains.stopExplain).toHaveBeenCalledWith({ project: P, run: "r1" });
    expect(page()).toContain("It was stopped, and nothing was saved.");
  });

  it("says why one failed and tries the same subject again", async () => {
    runs = [run({ state: FAILED, reason: "Claude Code is not signed in on this machine: run claude there and sign in" })];
    navigate(`/widgets/records/explains/run/r1`);
    mount(<View />);
    await settled();
    expect(q("[role=alert]").textContent).toContain("not signed in on this machine");
    await click("Try again");
    expect(api.explains.startExplain).toHaveBeenCalledWith(expect.objectContaining({ subject: { case: "run", value: "r1" } }));
  });
});

describe("the runs above the list", () => {
  it("holds what runs and what failed in the last day, and no question", () => {
    const at = (h: number) => timestampFromDate(new Date(Date.now() - h * 3_600_000));
    const ids = shownRuns([
      run({ id: "a" }),
      run({ id: "b", state: FAILED, ended: at(2) }),
      run({ id: "c", state: INTERRUPTED, ended: at(30) }),
      run({ id: "d", state: STOPPED, ended: at(1) }),
      run({ id: "e", question: "why?" }),
      run({ id: "f", state: DONE, ended: at(1) }),
    ]).map((r) => r.id);
    expect(ids).toEqual(["a", "b"]);
  });

  it("reads the saved ones again when a run ends", async () => {
    runs = [run()];
    mount(<RecordsView project={P} kind={RecordKind.EXPLAIN} query="" />);
    await settled();
    const before = vi.mocked(api.records.listRecords).mock.calls.length;
    runs = [run({ state: DONE, record: "n" })];
    await moved();
    expect(vi.mocked(api.records.listRecords).mock.calls.length).toBe(before + 1);
    expect(document.querySelector("[data-run]")).toBeNull();
  });
});

describe("asking about an explain", () => {
  const ask = vi.fn();
  beforeEach(() => {
    ask.mockReset();
    vi.spyOn(api.explains, "askExplain").mockImplementation((async (r: { question: string; beat: number }) => {
      ask(r);
      const made = run({ id: "q1", question: r.question, beat: r.beat || 2, record: "n" });
      runs = [made];
      return { run: made };
    }) as never);
    navigate(`/widgets/records/explains/n`);
  });

  const send = async (box: Element, text: string) => {
    await type(box.querySelector("input")!, text);
    box.querySelector("form")!.requestSubmit();
    await settled();
  };

  it("answers under the beat, and the answer comes in place of the wait", async () => {
    mount(<View />);
    await settled();
    await click("Ask about this");
    await send(q("[data-beat='1'] .f-ask"), "why?");
    expect(ask).toHaveBeenCalledWith({ project: P, name: "n", beat: 1, question: "why?" });
    expect(q("[data-beat='1'] [role=status]").textContent).toMatch(/why\?Answering since \d\d:\d\d/);
    expect(document.querySelector("[data-beat='1'] .f-ask")).toBeNull();

    beats = [{ text: "one", questions: [{ question: "why?", answer: "because" }] }, { text: "two" }];
    runs = [run({ id: "q1", question: "why?", beat: 1, record: "n", state: DONE })];
    await moved();
    expect(q("[data-beat='1']").textContent).toContain("because");
    expect(q("[data-beat='1']").textContent).not.toContain("Answering");
  });

  it("puts a question about the whole under the last beat", async () => {
    mount(<View />);
    await settled();
    await send(document.querySelector(".f-beats > .f-ask")!, "and so?");
    expect(ask).toHaveBeenCalledWith(expect.objectContaining({ beat: 0 }));
    expect(q("[data-beat='2'] [role=status]").textContent).toContain("and so?");
  });

  it("keeps a question that failed under its beat, on a later visit too, and asks it again", async () => {
    runs = [run({ id: "q1", question: "why?", beat: 1, record: "n", state: FAILED, ended: timestampFromDate(new Date()), reason: "a usage limit was reached: resets 3pm" })];
    mount(<View />);
    await settled();
    expect(q("[data-beat='1'] [role=alert]").textContent).toContain("A usage limit was reached: resets 3pm");
    expect(q("[data-beat='1'] .f-asked").textContent).toContain("why?");
    const failed = runs[0];
    await click("Ask again");
    expect(ask).toHaveBeenCalledWith(expect.objectContaining({ beat: 1, question: "why?" }));
    runs = [...runs, failed];
    await moved();
    expect(document.querySelector("[data-beat='1'] [role=alert]")).toBeNull();
    expect(page()).toContain("Answering since");
  });

  it("asks a failed question about the whole about the whole again", async () => {
    runs = [run({ id: "q1", question: "and so?", beat: 2, whole: true, record: "n", state: INTERRUPTED, ended: timestampFromDate(new Date()), reason: "the daemon stopped while it ran" })];
    mount(<View />);
    await settled();
    await click("Ask again");
    expect(ask).toHaveBeenCalledWith(expect.objectContaining({ beat: 0, question: "and so?" }));
  });

  it("gives a stopped question back to its box", async () => {
    mount(<View />);
    await settled();
    await click("Ask about this");
    await send(q("[data-beat='1'] .f-ask"), "why?");
    await click("Stop");
    expect(q<HTMLInputElement>("[data-beat='1'] input").value).toBe("why?");
  });

  it("keeps what is typed under a beat that Back takes away", async () => {
    readingWay.set("beats");
    mount(<View />);
    await settled();
    await click("Next");
    [...document.querySelectorAll<HTMLButtonElement>("[data-beat='2'] button")].find((b) => b.textContent === "Ask about this")!.click();
    await settled();
    await type(q<HTMLInputElement>("[data-beat='2'] input"), "half");
    await click("Back");
    expect(document.querySelector("[data-beat='2']")).toBeNull();
    await click("Next");
    expect(q<HTMLInputElement>("[data-beat='2'] input").value).toBe("half");
  });

  it("keeps the reader's place when an answer lands from another device, and Enter in the box turns no beat", async () => {
    readingWay.set("beats");
    beats = [{ text: "one" }, { text: "two" }, { text: "three" }];
    mount(<View />);
    await settled();
    await click("Next");
    await click("Ask about this");
    const box = q<HTMLInputElement>("[data-beat='1'] input");
    await type(box, "half a thou");
    box.focus();
    await press("Enter");
    expect(document.querySelectorAll("[data-beat]").length).toBe(2);

    ask.mockClear();
    beats = [{ text: "one", questions: [{ question: "theirs", answer: "from the phone" }] }, { text: "two" }, { text: "three" }];
    runs = [run({ id: "q9", question: "theirs", beat: 1, record: "n", state: DONE })];
    await moved();
    expect(page()).toContain("from the phone");
    expect(document.querySelectorAll("[data-beat]").length).toBe(2);
    expect(q<HTMLInputElement>("[data-beat='1'] input").value).toBe("half a thou");
  });
});
