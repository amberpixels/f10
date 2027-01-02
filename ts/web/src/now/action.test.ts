import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";

import { NextSchema, PrRefSchema, ProgressSchema } from "../../../gen/f10/v1/board_pb";
import { DayTaskSchema, DayTaskState } from "../../../gen/f10/v1/day_pb";
import { TaskRefSchema } from "../../../gen/f10/v1/tasks_pb";
import { verbOf } from "../task/action";
import { actionOf, fixLine, type May, moveKey, nextOf } from "./action";

type Init = MessageInitShape<typeof DayTaskSchema>;
const all: May = { answer: true, forward: true, start: true, finish: true };
const you = (move = "", o: MessageInitShape<typeof ProgressSchema> = {}) =>
  create(ProgressSchema, { step: "built", mover: "person", viewer: true, move, ...o });
const task = (command: string, o: Init = {}) =>
  create(DayTaskSchema, {
    task: create(TaskRefSchema, { id: "FT-2" }),
    state: DayTaskState.PLANNED,
    progress: you(),
    next: create(NextSchema, { command }),
    ...o,
  });
const pr = (state: string) => create(PrRefSchema, { number: 34, url: "https://example.com/pull/34", state });

describe("a task's key", () => {
  it.each<[string, string, Init, string | undefined, keyof May | undefined]>([
    ["a ready request", "f10 finish FT-2", { pr: pr("open") }, "Merge and finish", "finish"],
    ["one that merged already", "f10 finish FT-2", { pr: pr("merged") }, "Finish", "finish"],
    ["a parent with no request", "f10 finish FT-2", {}, "Finish", "finish"],
    ["another edition's finish", "acme finish FT-2", { pr: pr("open") }, "Merge and finish", "finish"],
    ["not started", "f10 start FT-2", {}, "Start", "start"],
    ["to review", "/f10:review FT-2", { progress: you("look it over", { about: { kind: "review" } }) }, "Review", "forward"],
    ["to review again", "/acme:review FT-2", { progress: you("look it over", { about: { kind: "review-again" } }) }, "Review again", "forward"],
    ["new commits after a review, with no command", "", { pr: pr("open"), review: "/acme:review FT-2", progress: you("look it over", { about: { kind: "review-again" } }) }, "Review again", "forward"],
    ["the same with no open request", "", { pr: pr("closed"), progress: you("review it again: 1 commit after the review", { about: { kind: "review-again" } }) }, undefined, undefined],
    ["a second round", "/f10:review FT-2", { progress: you("look it over", { round: 2 }) }, "Review again", "forward"],
    ["open findings", "/f10:resolve FT-2", {}, "Let agent fix it", "forward"],
    ["a red remote review", "/f10:resolve FT-2 ci", {}, "Let agent fix it", "forward"],
    ["half built", "/f10:ship FT-2", {}, "Go on with the build", "forward"],
    ["judged rethink", "/f10:plan FT-2", {}, "Plan it again", "forward"],
    ["a hold, over the next command", "f10 finish FT-2", { pr: pr("open"), settle: "/f10:catchup" }, "Let agent fix it", "forward"],
    ["a hold on a task that waits", "", { settle: "/f10:ci FT-2", progress: you("", { mover: "blocked", viewer: false }) }, "Let agent fix it", "forward"],
    ["a status to read", "/f10:status FT-2", {}, undefined, undefined],
    ["a verb nobody knows", "/f10:dance FT-2", {}, undefined, undefined],
    ["a name every object has", "/f10:constructor FT-2", {}, undefined, undefined],
    ["no command", "", {}, undefined, undefined],
    ["an agent's move", "/f10:review FT-2", { progress: you("at review", { mover: "agent" }), settle: "/f10:catchup" }, undefined, undefined],
    ["somebody else's move", "/f10:review FT-2", { progress: you("approve it", { viewer: false, who: "Mara" }) }, undefined, undefined],
    ["a move that names nobody", "f10 start FT-2", { progress: you("start it", { viewer: false }) }, "Start", "start"],
    ["one that landed", "f10 finish FT-2", { state: DayTaskState.FINISHED }, undefined, undefined],
    ["one whose request closed", "/f10:review FT-2", { state: DayTaskState.CLOSED }, undefined, undefined],
  ])("for %s", (_, command, o, label, needs) => {
    const t = task(command, o);
    expect(actionOf(t, all, false)?.label).toBe(label);
    // without the one permission it needs there is no key, and no other in its place
    if (needs) expect(actionOf(t, { ...all, [needs]: false }, false)).toBeUndefined();
    expect(actionOf(t, {}, false)).toBeUndefined();
  });

  it("sends nothing where no agent is, and to none that waits in its terminal", () => {
    const sent = [task("/f10:review FT-2"), task("", { settle: "/f10:catchup" })];
    for (const t of sent) {
      expect(actionOf({ ...t, agentHere: true }, all, false)?.kind).toBe("send");
      expect(actionOf({ ...t, agentHere: false }, all, false)).toBeUndefined();
      expect(actionOf({ ...t, progress: you("answer its agent", { agentWait: {} }) }, all, false)).toBeUndefined();
    }
    // a start and a finish need no agent
    expect(actionOf(task("f10 start FT-2", { agentHere: false }), all, false)?.kind).toBe("start");
    expect(actionOf(task("f10 finish FT-2", { agentHere: false, settle: "" }), all, false)?.kind).toBe("finish");
  });

  it("is Answer while a question is open, whatever else the task offers", () => {
    for (const o of [{ settle: "/f10:catchup" }, { pr: pr("open") }, { progress: you("at review", { mover: "agent" }) }]) {
      expect(actionOf(task("f10 finish FT-2", o), all, true)).toEqual({ kind: "answer", label: "Answer" });
      expect(actionOf(task("f10 finish FT-2", o), { ...all, answer: false }, true)).toBeUndefined();
    }
  });

  it("is none while the move is the question and the question is not known", () => {
    for (const command of ["f10 finish FT-2", "/f10:review FT-2", "f10 start FT-2"])
      for (const settle of ["", "/f10:catchup"])
        expect(actionOf(task(command, { settle, progress: you("pick one", { about: { kind: "answer" } }) }), all, false)).toBeUndefined();
  });

  it("sends the command as the Day gave it", () => {
    expect(actionOf(task("/f10:resolve FT-2 ci"), all, false)).toMatchObject({ kind: "send", command: "/f10:resolve FT-2 ci" });
    expect(actionOf(task("", { settle: "/f10:catchup" }), all, false)).toMatchObject({ kind: "send", command: "/f10:catchup" });
    expect(actionOf(task("", { pr: pr("open"), review: "/acme:review FT-2" }), all, false)).toMatchObject({ command: "/acme:review FT-2" });
    expect(verbOf("/f10:catchup")).toBe("catchup");
    expect(verbOf("")).toBe("");
  });
});

describe("what an agent would fix", () => {
  it.each([
    ["findings", "open findings"],
    ["changes-requested", "asked for changes"],
    ["conflict", "conflicts with its base"],
    ["behind", "behind its base"],
    ["checks-red", "checks failed"],
  ])("is said for %s, unless the move is about it", (hold, words) => {
    const t = (about: string, settle = "/f10:x") => task("", { settle, progress: you("look it over", { holds: ["review", hold], about: { hold: about } }) });
    expect(fixLine(t(""))).toContain(words);
    expect(fixLine(t(hold))).toBe("");
    expect(fixLine(t("", ""))).toBe("");
  });

  it("is said under a stopped run whose note happens to name it", () => {
    const stopped = you("ship failed: the checks are red", { holds: ["checks-red"], about: { what: "ship failed", why: "the checks are red" } });
    expect(fixLine(task("", { settle: "/f10:ci FT-2", progress: stopped }))).toContain("checks failed");
  });
});

describe("the next task", () => {
  it("is the first planned one on the reader's move", () => {
    const at = (id: string, o: Init) => task("", { task: create(TaskRefSchema, { id }), ...o });
    const tasks = [
      at("FT-1", { state: DayTaskState.FINISHED }),
      at("FT-2", { progress: you("", { mover: "agent" }) }),
      at("FT-3", { state: DayTaskState.CLOSED }),
      at("FT-4", {}),
      at("FT-5", { progress: you("", { viewer: false }) }),
    ];
    expect(nextOf(tasks)?.task?.id).toBe("FT-4");
    expect(nextOf(tasks, [tasks[3]])?.task?.id).toBe("FT-5");
    expect(nextOf(tasks.slice(0, 3))).toBeUndefined();
    expect(moveKey(tasks[1])).not.toBe(moveKey(tasks[3]));
  });
});
