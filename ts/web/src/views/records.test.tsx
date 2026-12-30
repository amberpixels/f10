import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { render } from "preact";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { TaskCardSchema } from "../../../gen/f10/v1/artifacts_pb";
import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import { type AuditBlockSchema, GetRecordResponseSchema, MovedSchema, MovedState, RecordKind, RecordSchema } from "../../../gen/f10/v1/records_pb";
import { P as PROC } from "../api";
import { mount, press, q, settled, type, unmountAll } from "../kit/testing";
import { ExplainLinks } from "../records/ExplainLinks";
import { countWords, movedWords, rangeWords } from "../records/words";
import { navigate, route } from "../router";
import { caller } from "../session";
import { KeyBar } from "../shell/KeyBar";
import { useShortcuts } from "../shell/keys";
import { placeOf, switchHref, tabOf, tabs } from "../shell/pages";
import { api, rememberTitles, setProject } from "../store";
import { AuditView } from "./Audit";
import { ExplainView, readingWay } from "./Explain";
import { RecordsView } from "./Records";
import { TaskView } from "./Task";

const P = "github.com/acme/widgets";
const { EXPLAIN, AUDIT } = RecordKind;

const record = (name: string, o: MessageInitShape<typeof RecordSchema> = {}) =>
  create(RecordSchema, { kind: EXPLAIN, name, subject: `About ${name}`, written: timestampFromDate(new Date()), ...o });

const all = (sel: string, root: ParentNode = document) => [...root.querySelectorAll<HTMLElement>(sel)].map((e) => e.textContent);
const button = (text: string) => [...document.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent === text)!;

beforeEach(() => {
  caller.value = create(CallerSchema, { local: true });
  setProject(P);
  readingWay.set("whole");
  Element.prototype.scrollIntoView = vi.fn();
});

afterEach(() => {
  unmountAll();
  vi.restoreAllMocks();
  localStorage.clear();
});

describe("where the records stand", () => {
  it("puts both lists and each record under one tab", () => {
    for (const path of ["/explains", "/audits", "/explain", "/audit"]) {
      expect(placeOf(path)).toBe(path);
      expect(tabOf(path)).toBe("/explains");
    }
    expect(tabs().map((t) => t.label)).toContain("Records");
  });

  it("goes from a record to its list in another project, and keeps a list", () => {
    expect(switchHref("b", "/audit")).toBe("/audits?p=b");
    expect(switchHref("b", "/explain")).toBe("/explains?p=b");
    expect(switchHref("b", "/audits")).toBe("/audits?p=b");
  });

  it("has no tab for a token that may read no record", () => {
    caller.value = create(CallerSchema, { procedures: [] });
    expect(tabs().map((t) => t.label)).not.toContain("Records");
  });
});

describe("the words", () => {
  const moved = (o: MessageInitShape<typeof MovedSchema>) => movedWords(create(MovedSchema, o));
  it("says how far the code moved", () => {
    expect(moved({ state: MovedState.COUNTED })).toBe("Current");
    expect(moved({ state: MovedState.COUNTED, commits: 1 })).toBe("1 commit since");
    expect(moved({ state: MovedState.COUNTED, commits: 4, branchGone: true, against: "main" })).toBe("4 commits since on main, its branch is gone");
    expect(moved({ state: MovedState.BRANCH_GONE })).toBe("Its branch is gone");
    expect(moved({ state: MovedState.REWRITTEN })).toBe("Its branch was rewritten since");
    expect(moved({ state: MovedState.UNKNOWN, reason: "a shallow clone" })).toBe("Not known how far the code moved: a shallow clone");
    expect(movedWords(undefined)).toBe("Not known how far the code moved");
  });

  it("names the range an audit read", () => {
    const sha = "c8ed20613d4475959dd3f48cbb1a362a8f12e1b3";
    expect(rangeWords({ base: `v1 ${sha}`, commit: sha })).toBe("v1 c8ed206 to c8ed206");
    expect(rangeWords({ base: "all", commit: sha })).toBe("Everything up to c8ed206");
    expect(rangeWords({ base: "", commit: sha })).toBe("");
  });

  it("gives no count that would leave findings out", () => {
    expect(countWords({ bugs: 2, findings: 12 })).toBe("12 findings");
    expect(countWords({ bugs: 0, findings: 0 })).toBe("No findings");
    expect(countWords({ bugs: 19 })).toBe("19 bugs, the rest not counted");
    expect(countWords({})).toBe("Findings not counted");
  });
});

describe("a list", () => {
  it("links each record, whatever its name, and says what it is about", async () => {
    vi.spyOn(api.records, "listRecords").mockResolvedValue({
      records: [record("archive/FT-1", { task: "FT-1", asked: "very short", moved: { state: MovedState.COUNTED, commits: 3 } })],
      total: 1,
    } as never);
    mount(<RecordsView project={P} kind={EXPLAIN} query="" />);
    await settled();
    expect(q(".f-rows a").getAttribute("href")).toBe(`/explain?p=${encodeURIComponent(P)}&n=archive%2FFT-1`);
    expect(q(".f-rows").textContent).toMatch(/Asked: very short.*FT-1just now$/);
  });

  it("shows a task's id once, and more of the code only where its files changed", async () => {
    rememberTitles(P, [{ id: "FT-1", title: "Retry" }]);
    const moved = { state: MovedState.COUNTED, commits: 3 };
    const list = vi.spyOn(api.records, "listRecords").mockResolvedValue({
      records: [
        record("a", { task: "FT-1", subject: "FT-1: Retry", moved: { state: MovedState.UNKNOWN, reason: "the record names no commit" } }),
        record("b", { task: "FT-1", subject: "FT-12: Retry", paths: ["a.go"], moved }),
        record("c", { subject: "a.go", paths: ["a.go"], moved }),
      ],
      total: 3,
    } as never);
    mount(<RecordsView project={P} kind={EXPLAIN} query="" />);
    await settled();
    expect(list.mock.lastCall![0]).toMatchObject({ latest: true });
    expect(all(".f-rows > li")).toEqual(["RetryFT-1just now", "FT-12: RetryFT-1. Its code changed sincejust now", "a.goIts code changed sincejust now"]);
  });

  it("tells two explains with one title apart by the question, else by the time", async () => {
    const at = (h: number) => timestampFromDate(new Date(2026, 0, 5, h, 30));
    vi.spyOn(api.records, "listRecords").mockResolvedValue({
      records: [record("a", { subject: "Plan", written: at(9) }), record("b", { subject: "Plan", written: at(14) }), record("c", { subject: "Plan", asked: "why?", written: at(15) })],
      total: 3,
    } as never);
    mount(<RecordsView project={P} kind={EXPLAIN} query="" />);
    await settled();
    expect(all(".f-rows > li").map((r) => r!.replace(/ 20\d\d/, ""))).toEqual(["Plan5 Jan, 09:30", "Plan5 Jan, 14:30", "PlanAsked: why?5 Jan"]);
  });

  it("says how many findings an audit has", async () => {
    vi.spyOn(api.records, "listRecords").mockResolvedValue({ records: [record("a", { kind: AUDIT, findings: 12, bugs: 3 })], total: 1 } as never);
    mount(<RecordsView project={P} kind={AUDIT} query="" />);
    await settled();
    expect(q(".f-rows").textContent).toContain("12 findings");
    expect(q(".f-rows a").getAttribute("href")).toContain("/audit?");
  });

  it("drops a late answer to an older search, and keeps the search in the address", async () => {
    let late = (_: unknown) => {};
    vi.spyOn(api.records, "listRecords").mockImplementation(((req: { subject: string }) =>
      req.subject === "gr" ? new Promise((r) => (late = r)) : Promise.resolve({ records: [record(req.subject || "all")], total: 1 })) as never);
    navigate(`/explains?p=${P}`);
    mount(<RecordsView project={P} kind={EXPLAIN} query="" />);
    await settled();
    const field = q<HTMLInputElement>("[role=searchbox]");
    await type(field, "gr");
    await settled(260);
    await type(field, "grace");
    await settled(260);
    late({ records: [record("old")], total: 1 });
    await settled();
    expect(all(".f-rows b")).toEqual(["About grace"]);
    expect(route.value.q.get("q")).toBe("grace");
  });

  it("follows an address that lost its search, as the tab's has", async () => {
    vi.spyOn(api.records, "listRecords").mockImplementation((async (req: { subject: string }) => ({ records: [record(req.subject || "all")], total: 1 })) as never);
    const root = mount(<RecordsView project={P} kind={EXPLAIN} query="grace" />);
    await settled();
    expect(all(".f-rows b")).toEqual(["About grace"]);
    render(<RecordsView project={P} kind={EXPLAIN} query="" />, root);
    await settled(260);
    expect(q<HTMLInputElement>("[role=searchbox]").value).toBe("");
    expect(all(".f-rows b")).toEqual(["About all"]);
  });

  it("shows more, and says when there is nothing", async () => {
    const list = vi.spyOn(api.records, "listRecords").mockResolvedValue({ records: [record("a")], total: 61 } as never);
    mount(<RecordsView project={P} kind={EXPLAIN} query="" />);
    await settled();
    button("Show 50 more").click();
    await settled(260);
    expect(list.mock.lastCall![0]).toMatchObject({ limit: 100 });
    unmountAll();

    list.mockResolvedValue({ records: [], total: 0 } as never);
    mount(<RecordsView project={P} kind={AUDIT} query="" />);
    await settled();
    expect(q(".f-empty").textContent).toContain("No audit is saved yet");
    unmountAll();

    list.mockRejectedValue(new ConnectError("the disk is gone", Code.Internal));
    mount(<RecordsView project={P} kind={AUDIT} query="" />);
    await settled();
    expect(q(".f-notice").textContent).toContain("The audits were not read: the disk is gone");
  });
});

const paced = create(GetRecordResponseSchema, {
  record: record("grace", { subject: "Grace period", title: "Grace period" }),
  text: "whole",
  intro: "The intro.",
  beats: [{ text: "Beat one.", questions: [{ question: "Why?", answer: "Because." }] }, { text: "Beat two." }, { text: "Beat three." }],
  settled: "It is a delay.",
});

/** Page is an explain with the shortcuts on, as the shell has them. */
function Page() {
  useShortcuts();
  return (
    <>
      <ExplainView project={P} name="grace" />
      <KeyBar />
    </>
  );
}

describe("an explain", () => {
  const open = async (got = paced) => {
    const get = vi.spyOn(api.records, "getRecord").mockResolvedValue(got);
    mount(<Page />);
    await settled();
    return get;
  };
  const beats = () => all(".f-beat > .f-doc").map((t) => t!.trim());

  it("reads whole, each question under its beat", async () => {
    await open();
    expect(beats()).toEqual(["Beat one.", "Beat two.", "Beat three."]);
    expect(q(".f-beat").textContent).toMatch(/Beat one\.\s*Question: Why\?\s*Because\./);
    expect(document.body.textContent).toContain("It is a delay.");
    expect(all("h1")).toEqual(["Grace period"]);
  });

  it("goes on by Enter, the arrows and the Next key, and asks nobody", async () => {
    readingWay.set("beats");
    const get = await open();
    expect(beats()).toEqual(["Beat one."]);
    expect(document.body.textContent).toContain("Because.");
    expect(q(".f-paces .at").textContent).toBe("1 of 3");
    expect(all(".f-keys kbd")).toContain("Enter or →");
    expect(all(".f-keys").join()).not.toContain("ARROW");
    await press("ArrowLeft");
    expect(beats().length).toBe(1);
    await press("Enter");
    expect(beats().length).toBe(2);
    await press("ArrowLeft");
    expect(beats().length).toBe(1);
    await press("ArrowRight");
    expect(document.body.textContent).not.toContain("It is a delay.");
    button("Next").focus();
    // Enter on the key is the key's own press, which the browser turns into this click
    expect(await press("Enter")).toBe(false);
    expect(beats().length).toBe(2);
    button("Next").click();
    await settled();
    expect(beats().length).toBe(3);
    expect(button("Next")).toBeUndefined();
    expect(document.body.textContent).toContain("It is a delay.");
    await press("Enter");
    expect(beats().length).toBe(3);
    expect(get).toHaveBeenCalledTimes(1);
  });

  it("moves the focus to Next when the way is picked, so Enter goes on, and keeps the way", async () => {
    await open();
    button("By beats").focus();
    button("By beats").click();
    await settled();
    expect(document.activeElement).toBe(button("Next"));
    expect(localStorage.getItem("f10.explain.way")).toBe("beats");
  });

  it("leaves Enter to a link", async () => {
    readingWay.set("beats");
    await open();
    q<HTMLAnchorElement>(".f-back").focus();
    expect(await press("Enter")).toBe(false);
    expect(beats().length).toBe(1);
  });

  it("shows an old record as its text, with a title of its own kept", async () => {
    await open(create(GetRecordResponseSchema, { record: record("old", { subject: "old", title: "Merge" }), text: "# Merge\n\nWords.\n\n> Q: why?\n\nSo." }));
    expect(q(".f-seg")).toBeNull();
    expect(q(".f-doc").textContent).toMatch(/Merge\s*Words\.\s*Q: why\?\s*So\./);
  });

  it("opens its earlier versions, and says when it is one", async () => {
    const at = (h: number) => timestampFromDate(new Date(2026, 0, 5, h, 30));
    const versions = [record("grace", { written: at(15) }), record("old", { written: at(9), read: 3, beats: 7 })];
    await open(create(GetRecordResponseSchema, { ...paced, versions }));
    expect(q(".f-fold > summary").textContent).toBe("1 earlier version");
    expect(q(".f-fold a").getAttribute("href")).toContain("n=old");
    expect(q(".f-fold a").textContent).toMatch(/^5 Jan.*, 09:30, read 3 of 7$/);
    expect(q(".f-notice")).toBeNull();
    unmountAll();

    await open(create(GetRecordResponseSchema, { ...paced, record: versions[1], versions }));
    expect(q(".f-notice").textContent).toContain("This is an earlier version");
    expect(q(".f-notice a").getAttribute("href")).toContain("n=grace");
    expect(q(".f-fold a")).toBeNull();
  });

  it("says when the record is gone", async () => {
    vi.spyOn(api.records, "getRecord").mockRejectedValue(new ConnectError("no such record", Code.NotFound));
    mount(<Page />);
    await settled();
    expect(q(".f-empty").textContent).toContain("No record has this name");
  });
});

describe("an audit", () => {
  type Block = MessageInitShape<typeof AuditBlockSchema>;
  const open = async (sections: { title?: string; blocks?: Block[] }[], text = "") => {
    vi.spyOn(api.records, "getRecord").mockResolvedValue(
      create(GetRecordResponseSchema, { record: record("a", { kind: AUDIT, subject: "since v1", findings: 2 }), text, sections }),
    );
    const root = mount(<AuditView project={P} name="a" />);
    await settled();
    return root;
  };
  const bug: Block = { text: "### B1 - a seat is lost - verified\nThe whole bug.", finding: { number: "B1", ids: ["cart-1"], title: "a seat is lost", state: "verified", where: "cart/seat.go:12", tasks: ["FT-7"] } };

  it("opens with the verdict, then the findings, then the rest folded", async () => {
    const root = await open([
      { blocks: [{ text: "window: v1\nodd: line\n\n" }] },
      { title: "Pain map", blocks: [{ text: "- cart: 2 halts\n" }] },
      { title: "Bugs", blocks: [bug, { text: "\nA line in no known shape.\n" }] },
      {
        title: "Phases",
        blocks: [
          { text: "#### Cluster A - holds\n" },
          { text: "- cart-1 (B1) - high\n  target: one hold", finding: { number: "B1", ids: ["cart-1"], title: "one hold", severity: "high", sameAs: 1 } },
          { text: "- cart-2 - low\n  target: one clock", finding: { ids: ["cart-2"], title: "one clock", severity: "low" } },
        ],
      },
      { title: "Verdict", blocks: [{ text: "It is sound.\n" }] },
      { title: "Probes" },
    ]);
    expect(all("h2", root)).toEqual(["Verdict", "Bugs", "Phases"]);
    expect(all(".f-fold > summary", root)).toEqual(["How it opens", "Pain map"]);
    expect(root.textContent).toContain("odd: line");
    expect(root.textContent).toContain("A line in no known shape.");
    expect(root.textContent).toContain("Cluster A - holds");
    expect(root.textContent).toContain("Nothing under Probes.");

    const rows = all(".f-rows > li", root);
    expect(rows[0]).toMatch(/^VerifiedA seat is lostB1, high severitycart\/seat\.go:12Became FT-7/);
    expect(rows[1]).toBe("AboveB1: A seat is lost");
    expect(rows[2]).toMatch(/^LowOne clock/);

    // opened, a finding listed twice shows both of its blocks
    expect(root.textContent).not.toContain("The whole bug.");
    const row = q<HTMLDetailsElement>(".f-finding details", root);
    row.open = true;
    row.dispatchEvent(new Event("toggle"));
    await settled();
    expect(row.textContent).toContain("The whole bug.");
    expect(row.textContent).toContain("target: one hold");
    expect(q(".became a", root).getAttribute("href")).toContain("/task?");
    expect(q("summary a", root)).toBeNull();
  });

  it("keeps the case of a title that opens with code", async () => {
    const root = await open([{ title: "Bugs", blocks: [{ text: "x", finding: { number: "B1", title: "`shop start` hangs" } }] }]);
    expect(q("summary b", root).textContent).toBe("shop start hangs");
  });

  it("reads a report it knows nothing of as text", async () => {
    const root = await open([{ title: "Notes", blocks: [{ text: "words" }] }], "## Notes\n\nwords");
    expect(q(".f-doc", root).textContent).toMatch(/Notes\s*words/);
    expect(q(".f-fold", root)).toBeNull();
  });
});

describe("a task's explains", () => {
  it("links them from its page, and draws no part for none where none can be started", async () => {
    caller.value = create(CallerSchema, { procedures: [PROC.card, PROC.getRecord, PROC.listRecords] });
    vi.spyOn(api.runs, "getRunStatus").mockResolvedValue({ runs: [], subtasks: [] } as never);
    const card = vi.spyOn(api.artifacts, "getTaskCard");
    for (const explains of [[record("grace")], []]) {
      card.mockResolvedValue({ card: create(TaskCardSchema, { task: { id: "FT-2" }, explains }) } as never);
      const root = mount(<TaskView root={P} task="FT-2" />);
      await settled();
      expect(all(".part > h2", root).includes("Explains")).toBe(explains.length > 0);
      unmountAll();
    }
    const root = mount(<ExplainLinks records={[record("grace")]} project={P} />);
    expect(q("a", root).getAttribute("href")).toContain("n=grace");
  });
});
