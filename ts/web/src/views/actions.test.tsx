import { create } from "@bufbuild/protobuf";
import { timestampFromMs } from "@bufbuild/protobuf/wkt";
import { Code } from "@connectrpc/connect";
import { render } from "preact";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  ArtifactSchema,
  CardActionKind,
  CardActionSchema,
  CardFindingSchema,
  CardVerdictSchema,
  FindingsRoundSchema,
  type TaskCard,
  TaskCardSchema,
} from "../../../gen/f10/v1/artifacts_pb";
import { PrRefSchema, ProgressSchema } from "../../../gen/f10/v1/board_pb";
import { CheckSchema, FinishPreviewSchema, HeadChecksSchema, RunSchema } from "../../../gen/f10/v1/runs_pb";
import { refusal } from "../api";
import { settled } from "../kit/testing";
import { keysNow } from "../shell/keys";
import { keyOf, verbOf } from "../task/action";
import { bodyOf } from "../task/Document";
import { Findings, roundsOf } from "../task/Findings";
import { doesLine, whyNot } from "../task/FinishPanel";
import { Mover } from "../task/Mover";
import { keysOf } from "../task/move";
import { type MoveCalls, MovePanel } from "../task/MovePanel";
import { Verdicts } from "../task/Verdict";
import { known, knowing } from "../testing";
import { refused } from "../refused";

const P = "/code/widgets";

beforeEach(() => knowing(known("widgets"), known("gadgets")));
const roots: Element[] = [];

function mount(node: preact.ComponentChild) {
  const root = document.createElement("div");
  document.body.append(root);
  roots.push(root);
  render(node, root);
  return root;
}

// long enough for effects, which run on a frame, on a busy machine too
const tick = () => settled();

const ALL = { finish: true, start: true, resume: true, forward: true };
const NONE = { finish: false, start: false, resume: false, forward: false };

type Init = {
  move?: string;
  /** What the move is about. Its words alone never decide, so the moves here are not the daemon's. */
  kind?: string;
  mover?: string;
  who?: string;
  viewer?: boolean;
  step?: string;
  next?: string;
  actions?: CardActionKind[];
  pr?: string;
  agentHere?: boolean;
  waits?: boolean;
};

/** about is a move in its two parts, as the daemon sends them. */
const about = (move: string, kind = "") => {
  const [what, ...why] = move.split(": ");
  return { what, why: why.join(": "), kind };
};

const REVIEW = { kind: CardActionKind.REVIEW, command: "/acme:review FT-2" };
const reviews = (o: Init) => !!o.kind?.startsWith("review") && (o.pr ?? "open") === "open";

const card = (o: Init = {}) =>
  create(TaskCardSchema, {
    task: { id: "FT-2", title: "Sort the list" },
    pr: o.pr === "" ? undefined : create(PrRefSchema, { number: 34, url: "https://example.com/pull/34", state: o.pr ?? "open" }),
    progress: o.move === undefined ? undefined : create(ProgressSchema, { step: o.step ?? "built", mover: o.mover ?? "person", who: o.who ?? "", viewer: o.viewer ?? false, move: o.move, about: o.move ? about(o.move, o.kind) : undefined, agentWait: o.waits ? { kind: "permission", tool: "Bash", workspace: "FT-2" } : undefined }),
    agentHere: o.agentHere,
    next: o.next ? { command: o.next } : undefined,
    actions: (o.actions ?? []).map((kind) => create(CardActionSchema, { kind, command: kind === CardActionKind.SETTLE ? "/f10:resolve FT-2" : "" })).concat(reviews(o) ? [create(CardActionSchema, REVIEW)] : []),
  });

const calls = (o: Partial<MoveCalls> = {}): MoveCalls => ({
  preview: vi.fn(async () => undefined),
  confirm: vi.fn(async () => "Finished."),
  start: vi.fn(async () => "Started."),
  resume: vi.fn(async () => "Batch 7 resumed."),
  send: vi.fn(async () => "Sent to the agent."),
  ...o,
});

const panel = (c: TaskCard, o: Partial<Parameters<typeof MovePanel>[0]> = {}) => (
  <MovePanel card={c} project={P} may={ALL} calls={calls()} here asking={false} inbox="/inbox" waits={[]} changed={() => {}} {...o} />
);

const merge = (o: { state?: string; choices?: string[]; does?: string } = {}) =>
  create(FinishPreviewSchema, {
    does: o.does ?? "merge",
    pr: "https://example.com/pull/34",
    prNumber: 34,
    head: "h3adh3adh3ad",
    choices: o.choices ?? [],
    checks: create(HeadChecksSchema, {
      state: o.state ?? "green",
      failed: o.state === "red" ? [create(CheckSchema, { name: "lint", url: "https://ci/lint" })] : [],
      running: o.state === "pending" ? [create(CheckSchema, { name: "test" })] : [],
    }),
  });

const button = (root: Element, label: string) => [...root.querySelectorAll("button")].find((b) => b.textContent === label);
const keys = (root: Element) => [...root.querySelectorAll(".keys > *")].map((b) => b.textContent);
const primary = (root: Element) => [...root.querySelectorAll(".f-btn.primary")].map((b) => b.textContent);

afterEach(() => {
  for (const r of roots.splice(0)) render(null, r);
  vi.restoreAllMocks();
  document.body.innerHTML = "";
});

describe("a step f10 takes itself", () => {
  const at = (minutes: number) => timestampFromMs(Date.now() - minutes * 60_000 - 5_000);
  const stepping = (slow: number, look: string) => {
    const c = card({ move: "waiting for CI", mover: "daemon", actions: [CardActionKind.FINISH, CardActionKind.SETTLE] });
    Object.assign(c.progress!, { since: at(24), slowAt: at(slow), look });
    return c;
  };

  it("says what and since when, and offers no key", () => {
    const run = create(RunSchema, { note: "main came in with a conflict", next: "run it by hand" });
    const root = mount(panel(stepping(-5, "https://ci/run/1"), { run }));
    expect(root.querySelector("h2")!.textContent).toBe("f10: waiting for CI, 24m");
    expect(root.querySelectorAll("button, a, .f-btn")).toHaveLength(0);
    expect(root.textContent).not.toContain("by hand");
  });

  it("says where to look once it is slow", () => {
    const run = mount(panel(stepping(5, "https://ci/run/1")));
    expect(run.querySelector("h2")!.textContent).toBe("f10: waiting for CI, 24m, slow");
    expect(run.querySelector("a")!.getAttribute("href")).toBe("https://ci/run/1");
    expect(mount(panel(stepping(5, "/state/FT-2.log"))).querySelector("code")!.textContent).toBe("/state/FT-2.log");
  });
});

describe("a next command's key", () => {
  it("is read by the verb, whatever the edition's name", () => {
    for (const [command, verb, label] of [
      ["f10 finish FT-2", "finish", "Finish"],
      ["acme start FT-2", "start", "Start"],
      ["/f10:review FT-2", "review", "Review"],
      ["/acme-x:resolve FT-2", "resolve", "Let agent fix it"],
      ["/f10:resolve FT-2 ci", "resolve", "Let agent fix it"],
      ["/f10:ship FT-2", "ship", "Go on with the build"],
      ["/f10:plan FT-2", "plan", "Plan it again"],
      ["f10 status FT-2", "status", undefined],
      ["", "", undefined],
    ] as const) {
      expect(verbOf(command), command).toBe(verb);
      expect(keyOf(command)?.label, command).toBe(label);
    }
    expect(keyOf("f10 finish X", { step: "done" })!.label).toBe("Clean up");
    expect(keyOf("f10 finish X", { step: "ready", open: true })!.label).toBe("Merge and finish");
  });
});

describe("whose move it is", () => {
  it("gives each move its tab, its words and its keys", () => {
    const { FINISH, OPEN_PR, START, RESUME, SETTLE } = CardActionKind;
    const table: [string, Init, string, string, string[], string[]][] = [
      ["yours", { move: "look it over", kind: "review", viewer: true, who: "ana", next: "/acme:review FT-2" }, "Your move", "Look it over", ["Review"], ["Review"]],
      ["yours, with no command from the board", { move: "look it over: 2 commits came in", kind: "review-again", viewer: true, who: "ana" }, "Your move", "Look it over", ["Review again"], ["Review again"]],
      ["nobody's by name", { move: "start it", step: "idea", next: "f10 start FT-2", actions: [START], pr: "" }, "Your move", "Start it", ["Start"], ["Start"]],
      ["a teammate's", { move: "sanity check and merge", who: "ben", step: "ready", next: "f10 finish FT-2", actions: [FINISH] }, "", "ben: sanity check and merge", ["Merge and finish"], []],
      ["an agent's", { move: "at review:local (5 of 9)", mover: "agent", next: "/acme:review FT-2", actions: [SETTLE] }, "", "Agent: at review:local (5 of 9)", [], []],
      ["blocked", { move: "waiting on FT-9", mover: "blocked", pr: "" }, "", "Blocked: waiting on FT-9", [], []],
      ["findings after new commits", { move: "look it over: 1 commit came in", kind: "review-again", viewer: true, who: "ana", next: "/f10:resolve FT-2", actions: [SETTLE] }, "Your move", "Look it over", ["Review again", "Let agent fix it"], ["Review again"]],
      ["new commits after a clean review, still ready on the board", { move: "look it over: 2 commits came in", kind: "review-again", viewer: true, who: "ana", next: "f10 finish FT-2", actions: [FINISH] }, "Your move", "Look it over", ["Review again", "Merge and finish"], ["Review again"]],
      ["a stopped batch first", { move: "ship halted", viewer: true, who: "ana", next: "/f10:ship FT-2", actions: [RESUME] }, "Your move", "Ship halted", ["Resume", "Go on with the build"], ["Resume"]],
      ["merged by hand", { move: "sanity check and merge", viewer: true, who: "ana", step: "ready", actions: [OPEN_PR] }, "Your move", "Sanity check and merge", ["Open PR to merge it"], ["Open PR to merge it"]],
      ["with no key of its own", { move: "take it out of draft", viewer: true, who: "ana", step: "reviewed" }, "Your move", "Take it out of draft", ["Open PR"], ["Open PR"]],
    ];
    for (const [name, init, tab, heading, all, first] of table) {
      const root = mount(panel(card(init)));
      expect(root.querySelector(".tab")?.textContent ?? "", name).toBe(tab);
      expect(root.querySelector("h2")!.textContent, name).toBe(heading);
      expect(keys(root), name).toEqual(all);
      expect(primary(root), name).toEqual(first);
      // what it says it runs is what its first key runs
      if (all[0] === "Resume") expect(root.querySelector("code")!.textContent).toBe("f10 resume FT-2");
    }
  });

  it("draws nothing with no move, no key and nothing to say", () => {
    expect(mount(panel(card({ move: "", mover: "", step: "done" }))).textContent).toBe("");
    expect(mount(panel(card())).textContent).toBe("");
  });

  it("opens a teammate's request where no branch of it is here to send to", () => {
    const theirs = card({ move: "look it over", kind: "review", viewer: true, who: "ana", next: "/acme:review FT-2" });
    const away = mount(panel(theirs, { here: false }));
    expect(keys(away)).toEqual(["Open PR to review it", "Review"]);
    expect(primary(away)).toEqual(["Open PR to review it"]);
    expect(keysOf(theirs, ALL, { asking: false, here: false }).review).toBeUndefined();
    // while that is being read nothing is called the first thing to press
    expect(primary(mount(panel(theirs, { here: undefined })))).toEqual([]);
  });

  it("decides nothing by a move's words", () => {
    for (const move of ["answer the question", "review it", "review it again: 1 commit after the review"]) {
      const c = card({ move, viewer: true, who: "ana" });
      expect(keys(mount(panel(c))), move).toEqual(["Open PR"]);
    }
    // a colon inside a part is no break
    const left = card({ move: "x", viewer: true });
    Object.assign(left.progress!, { move: "the CLI: its help", about: { ...left.progress!.about!, what: "the CLI: its help" } });
    expect(mount(panel(left)).querySelector("h2")!.textContent).toBe("The CLI: its help");
  });

  it("sends nothing while an agent waits for an answer", () => {
    const c = card({ move: "look it over", kind: "review", viewer: true, who: "ana", actions: [CardActionKind.SETTLE, CardActionKind.RESUME] });
    expect(keysOf(c, ALL, { asking: true, here: true })).toMatchObject({ keys: [{ kind: "resume" }], review: undefined });
    const q = card({ move: "pick one", kind: "answer", who: "ana", next: "/f10:resolve FT-2", actions: [CardActionKind.SETTLE] });
    expect(keys(mount(panel(q)))).toEqual(["Answer it in the Inbox"]);
  });

  it("says where an agent waits, and sends it nothing", () => {
    const c = card({ move: "answer its agent in the terminal: a permission for Bash, in workspace FT-2", viewer: true, waits: true, next: "/f10:ship FT-2", actions: [CardActionKind.SETTLE] });
    const root = mount(panel(c));
    expect(keys(root)).toEqual([]);
    expect(root.querySelector("h2")!.textContent).toBe("Answer its agent in the terminal");
    expect(root.textContent).toContain("A permission for Bash, in workspace FT-2");
    // the workspace is named after the task, and is no link to it
    expect(root.querySelector("a")).toBeNull();
    const line = mount(<Mover progress={c.progress!} project={P} />);
    expect([line.querySelector("a"), line.textContent]).toEqual([null, "You: answer its agent in the terminal: a permission for Bash, in workspace FT-2"]);
    expect(root.textContent).toContain("It cannot be answered from here.");
  });

  it("offers no key to send where no agent is, whatever the run says", () => {
    const review = { move: "look it over", kind: "review", viewer: true, who: "ana", next: "/acme:review FT-2" };
    const none = mount(panel(card({ ...review, agentHere: false })));
    expect(keys(none)).toEqual(["Open PR to review it"]);
    expect(primary(none)).toEqual(["Open PR to review it"]);
    // the run is not read yet, and the card knows already
    expect(primary(mount(panel(card({ ...review, agentHere: true }), { here: undefined })))).toEqual(["Review"]);
    const settle = card({ move: "settle 2 open findings", viewer: true, who: "ana", agentHere: false, actions: [CardActionKind.SETTLE, CardActionKind.FINISH] });
    expect(keysOf(settle, ALL, { asking: false, here: true }).keys.map((k) => k.kind)).toEqual(["finish"]);
  });

  it("offers only what the token may call", () => {
    const c = card({ move: "look it over", kind: "review", viewer: true, who: "ana", actions: [CardActionKind.FINISH, CardActionKind.START, CardActionKind.RESUME, CardActionKind.SETTLE] });
    const kinds = (may: Partial<typeof ALL>) => keysOf(c, { ...NONE, ...may }, { asking: false, here: true }).keys.map((k) => k.kind);
    expect(kinds({})).toEqual([]);
    expect(kinds({ start: true, resume: true })).toEqual(["resume", "start"]);
    expect(kinds({ finish: true, forward: true })).toEqual(["forward", "finish", "forward"]);
  });

  it("says why a run stopped once, and names a command that has no key", () => {
    const run = create(RunSchema, { note: "tests are red", next: "fix them", wait: "FT-9" });
    const root = mount(panel(card({ move: "ship failed: tests are red", viewer: true, who: "ana", next: "f10 status FT-2", pr: "" }), { run }));
    expect(root.textContent!.match(/tests are red/gi)).toHaveLength(1);
    expect(root.textContent).toContain("Waiting on FT-9");
    expect(root.textContent).toContain("Next: fix them");
    expect(root.querySelector("code")!.textContent).toBe("f10 status FT-2");
  });
});

describe("the panel's keys", () => {
  const review = card({ move: "look it over: 1 commit came in", kind: "review-again", viewer: true, who: "ana" });
  const press = () => keysNow().find((k) => k.key === "R")?.run();

  it("sends the review once from R, and not again until the move has changed", async () => {
    let answer!: (s: string) => void;
    const send = vi.fn(() => new Promise<string>((r) => (answer = r)));
    const c = calls({ send });
    const root = mount(panel(review, { calls: c }));
    await tick();
    expect(keysNow()[0]).toMatchObject({ key: "R", label: "Review again" });
    press();
    await tick();
    press();
    expect(send.mock.calls).toEqual([["/acme:review FT-2"]]);
    answer("Sent to the agent.");
    await tick();
    expect(root.textContent).toContain("Sent to the agent.");
    expect(button(root, "Review again")).toBeUndefined();
    press();
    expect(send).toHaveBeenCalledTimes(1);
    // one the agent dropped can be sent again, by a plain key
    expect(primary(root)).toEqual([]);
    button(root, "Send it again")!.click();
    await tick();
    expect(send).toHaveBeenCalledTimes(2);
    answer("Sent to the agent.");
    await tick();

    render(panel(card({ move: "at review:local", mover: "agent" }), { calls: c }), root);
    await tick();
    render(panel(review, { calls: c }), root);
    await tick();
    expect(button(root, "Review again")).toBeDefined();
  });

  it("has no R where the move is another, and none left once the page is gone", async () => {
    const root = mount(panel(card({ move: "settle 2 open findings", viewer: true, who: "ana", actions: [CardActionKind.SETTLE] })));
    await tick();
    expect(keysNow().some((k) => k.key === "R")).toBe(false);
    render(panel(review), root);
    await tick();
    expect(keysNow().some((k) => k.key === "R")).toBe(true);
    render(null, root);
    await tick();
    expect(keysNow().some((k) => k.key === "R")).toBe(false);
  });

  it("keeps a result after the key that gave it has gone", async () => {
    const changed = vi.fn();
    const root = mount(panel(card({ move: "start it", step: "idea", actions: [CardActionKind.START] }), { changed }));
    button(root, "Start")!.click();
    await tick();
    expect(changed).toHaveBeenCalledTimes(1);
    render(panel(card({ move: "", mover: "", step: "done" }), { changed }), root);
    await tick();
    expect(root.textContent).toBe("Started.");
  });

  it("draws a refusal under the keys with its fix", async () => {
    const no = refused("f10: only a person merges in this project", "merge the PR on the forge", Code.FailedPrecondition);
    expect(refusal(no)).toEqual({ reason: "f10: only a person merges in this project", fix: "merge the PR on the forge" });
    expect(refusal(new Error("the daemon is stopping")).fix).toBe("");
    const root = mount(panel(review, { calls: calls({ send: () => Promise.reject(no) }) }));
    button(root, "Review again")!.click();
    await tick();
    expect(root.querySelector("[role=alert]")!.textContent).toBe("f10: only a person merges in this project merge the PR on the forge");
    expect(button(root, "Review again")).toBeDefined();
  });
});

describe("a finish", () => {
  const ready = card({ move: "sanity check and merge", viewer: true, who: "ana", step: "ready", actions: [CardActionKind.FINISH] });
  const more = { waits: [{ id: "FT-1", title: "Load the list" }], handoff: "/artifact?k=handoff" };

  it("shows what it will do, then confirms at the head that was shown", async () => {
    const c = calls({ preview: vi.fn(async () => merge()), confirm: vi.fn(async () => "Finished. Merged as m3rgem3.") });
    const root = mount(panel(ready, { calls: c, ...more }));
    button(root, "Merge and finish")!.click();
    await tick();
    expect(root.textContent).toContain("Merges the pull request");
    expect(root.textContent).toContain("at h3adh3a");
    expect(root.textContent).toContain("checks green");
    expect(root.textContent).toContain("Must land first: FT-1 Load the list");
    expect(root.querySelector('a[href*="k=handoff"]')).not.toBeNull();
    expect(c.confirm).not.toHaveBeenCalled();
    // the focus is on the panel, so a second Enter merges nothing
    expect(document.activeElement).toBe(root.querySelector(".f-finish"));

    button(root, "Confirm and merge")!.click();
    await tick();
    expect(c.confirm).toHaveBeenCalledWith("h3adh3adh3ad");
    expect(root.textContent).toContain("Finished. Merged as m3rgem3.");
    expect(root.querySelector(".f-finish")).toBeNull();
  });

  it("offers no confirmation on red or running checks, or on a question it cannot answer", async () => {
    expect(whyNot(merge())).toBe("");
    expect(whyNot(merge({ state: "red" }))).toContain("checks failed");
    expect(whyNot(merge({ state: "pending" }))).toContain("still running");
    expect(whyNot(merge({ choices: ["FT-2 is the last open subtask of FT-9"] }))).toContain("terminal");
    expect(whyNot(merge({ does: "cleanup" }))).toBe("");

    const preview = vi.fn().mockResolvedValueOnce(merge({ state: "red" })).mockResolvedValueOnce(merge({ state: "pending" })).mockResolvedValue(merge());
    const root = mount(panel(ready, { calls: calls({ preview }) }));
    button(root, "Merge and finish")!.click();
    await tick();
    expect(root.querySelector('a[href="https://ci/lint"]')).not.toBeNull();
    expect(root.querySelector("h3")!.textContent).toBe("This cannot merge yet");
    expect(keys(root.querySelector(".f-finish")!)).toEqual(["Look again", "Cancel"]);
    button(root, "Look again")!.click();
    await tick();
    expect(root.querySelector(".f-checks")!.textContent).toContain("test");
    button(root, "Look again")!.click();
    await tick();
    expect(button(root, "Confirm and merge")).toBeDefined();
  });

  it("gives the focus back on Cancel and on Escape", async () => {
    const root = mount(panel(ready, { calls: calls({ preview: async () => merge() }) }));
    for (const leave of [
      () => button(root, "Cancel")!.click(),
      () => root.querySelector(".f-finish")!.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })),
    ]) {
      button(root, "Merge and finish")!.click();
      await tick();
      leave();
      await tick();
      expect(root.querySelector(".f-finish")).toBeNull();
      expect(document.activeElement).toBe(button(root, "Merge and finish"));
    }
  });

  it("stays through its own merge when the card drops the key first", async () => {
    let answer!: (s: string) => void;
    const c = calls({ preview: async () => merge(), confirm: () => new Promise((r) => (answer = r)) });
    const root = mount(panel(ready, { calls: c }));
    button(root, "Merge and finish")!.click();
    await tick();
    button(root, "Confirm and merge")!.click();
    await tick();
    const done = card({ move: "", mover: "", step: "done", pr: "merged" });
    render(panel(done, { calls: c }), root);
    await tick();
    expect(root.querySelector(".f-finish")).not.toBeNull();
    answer("Finished.");
    await tick();
    expect(root.textContent).toBe("Finished.");
  });

  it("stays closed once a live read closed it, and looks again after a refusal", async () => {
    const c = calls({ preview: async () => merge(), confirm: () => Promise.reject(new Error("the head moved")) });
    const root = mount(panel(ready, { calls: c }));
    button(root, "Merge and finish")!.click();
    await tick();
    expect(button(root, "Look again")).toBeUndefined();
    button(root, "Confirm and merge")!.click();
    await tick();
    expect(root.querySelector("[role=alert]")!.textContent).toBe("the head moved");
    expect(button(root, "Look again")).toBeDefined();

    render(panel(card({ move: "fix the red checks", viewer: true, who: "ana", step: "reviewed" }), { calls: c }), root);
    await tick();
    expect(root.querySelector(".f-finish")).toBeNull();
    render(panel(ready, { calls: c }), root);
    await tick();
    expect(root.querySelector(".f-finish")).toBeNull();
    expect(button(root, "Merge and finish")).toBeDefined();
  });

  it("says what each outcome does", () => {
    const line = (does: string) => doesLine(create(FinishPreviewSchema, { does }));
    expect(line("cleanup")).toContain("merged already");
    expect(line("land-local")).toContain("never pushed");
    expect(line("spike")).toContain("archives its report");
    expect(line("close")).toBe("Closes the task. Nothing is merged.");
  });
});

describe("what was said about a task", () => {
  const settledBy: Record<string, string> = { "": "open", "fix in abc123": "fix", fix: "fix", skip: "skip", ask: "ask" };
  const round = (n: number, series: string, ...verdicts: string[]) =>
    create(FindingsRoundSchema, {
      file: create(ArtifactSchema, { name: `${series}/${n}`, series }),
      round: n,
      verdict: verdicts.length ? "findings" : "clean",
      findings: verdicts.map((verdict, i) => create(CardFindingSchema, { id: `${n}.${i}`, title: `finding ${n}.${i}`, severity: "major", verdict, settled: settledBy[verdict] ?? "", reason: "why", where: "a.go:1" })),
    });

  it("puts the last round on top, though the card lists the first one first", () => {
    const many = Array.from({ length: 10 }, (_, i) => round(i + 1, ""));
    const got = roundsOf([...many, round(1, "FT-2.2"), round(2, "FT-2.2"), round(1, "FT-2.1")]);
    expect(got.last!.round).toBe(10);
    expect(got.before.map((r) => r.round)).toEqual([9, 8, 7, 6, 5, 4, 3, 2, 1]);
    expect(got.old.map((r) => r.file!.name)).toEqual(["FT-2.2/2", "FT-2.2/1", "FT-2.1/1"]);
    expect(roundsOf([])).toEqual({ last: undefined, before: [], old: [] });
  });

  it("says how each finding was settled, and opens the fold that holds one nobody settled", () => {
    const root = mount(<Findings rounds={[round(1, "", "ask"), round(2, "", "fix in abc123", "skip", "ask", "", "later")]} href={() => "/f"} />);
    const words = [...root.querySelectorAll(".f-round")[0].querySelectorAll(".word")].map((w) => w.textContent);
    expect(words).toEqual(["Fixed", "Skipped", "Asks you", "Open", "Later"]);
    expect([...root.querySelectorAll(".f-round li:first-child p")].slice(0, 2).map((p) => p.textContent)).toEqual(["Major. Why", "a.go:1"]);
    expect(root.querySelector(".f-fold > summary")!.textContent).toBe("1 earlier round, 1 finding still waiting");
    expect(root.querySelector<HTMLDetailsElement>(".f-fold")!.open).toBe(true);

    const calm = mount(<Findings rounds={[round(1, "", "fix"), round(2, "")]} href={() => "/f"} />);
    expect(calm.textContent).toContain("It found nothing.");
    expect(calm.querySelector<HTMLDetailsElement>(".f-fold")!.open).toBe(false);

    const unread = create(FindingsRoundSchema, { file: create(ArtifactSchema, { name: "1" }), round: 1 });
    expect(mount(<Findings rounds={[unread]} href={() => "/f"} />).querySelector("a")!.getAttribute("href")).toBe("/f");
  });

  it("puts the last verdict on top", () => {
    const v = (verdict: string) => create(CardVerdictSchema, { verdict, judged: "plan", done: "folded", reason: "one change folds in" });
    const root = mount(<Verdicts verdicts={[v("rethink"), v("proceed")]} href={() => "/f"} />);
    expect(root.querySelector(".f-verdict")!.textContent).toBe("Proceed on the plan, foldedOne change folds in");
    expect(root.querySelector("summary")!.textContent).toBe("1 earlier verdict");
  });

  it("leaves out of a task's text what the header says", () => {
    expect(bodyOf("# FT-1: A title\n\nThe body · with a dot\n")).toBe("The body · with a dot\n");
    expect(bodyOf("The body alone")).toBe("The body alone");
  });
});
