import { describe, expect, it } from "vitest";

import { notesOf, startReply, taskList, upperIds } from "./start";

describe("taskList", () => {
  it("reads entries and a range", () => {
    expect(taskList("FT-1  FT-2")).toEqual({ ids: ["FT-1", "FT-2"], range: false });
    expect(taskList("FT-1 -- FT-2")).toEqual({ ids: ["FT-1", "FT-2"], range: true });
  });
  it("passes an order through whole, for the daemon to parse", () => {
    expect(taskList("FT-1,FT-2 FT-3@FT-1")).toEqual({ ids: ["FT-1,FT-2", "FT-3@FT-1"], range: false });
    expect(taskList("FT-1+FT-2:opus FT-4@FT-1@FT-3")).toEqual({ ids: ["FT-1+FT-2:opus", "FT-4@FT-1@FT-3"], range: false });
  });
});

describe("startReply", () => {
  it("tells a joined batch from a started one and a discussion", () => {
    const r = { batch: 4, attached: true, task: "", branch: "" };
    expect(startReply(r, "FT-1")).toBe("Joined batch 4");
    expect(startReply({ ...r, attached: false }, "FT-1 FT-2")).toBe("Batch 4 runs FT-1 FT-2");
    // one task started alone is drawn by name
    expect(startReply({ batch: 0, attached: false, task: "FT-1", branch: "FT-1/x" }, "FT-1")).toBe("");
  });

  it("says a start with no batch and no task is queued", () => {
    expect(startReply({ batch: 0, attached: false, task: "", branch: "" }, "FT-1")).toBe("Queued FT-1. It starts in a few seconds.");
  });
});

describe("upperIds", () => {
  it.each([
    ["ft-1 ft-2,ft-3", "FT-1 FT-2,FT-3"],
    ["ft-1+ft-2:opus-5 ft-4@ft-1@ft-3", "FT-1+FT-2:opus-5 FT-4@FT-1@FT-3"],
    ["ft-1-again", "FT-1-again"],
    ["#12 https://example.com/pull/7", "#12 https://example.com/pull/7"],
  ])("writes %s as %s", (typed, said) => expect(upperIds(typed)).toBe(said));
});

describe("notesOf", () => {
  // as `f10 start --discuss` prints it: the rows, a long title going on, then the notes
  const stdout = `task:       FT-1
title:      Load the board
            at once
url:      \u2197 https://example.com/issues/1
branch:     FT-1/load
path:       /code/widgets.FT-1-load
workspace:  w1
FT-1 is closed: opened a discussion instead
`;

  it("takes the warnings, and the notes under a lone task's report", () => {
    expect(notesOf({ stdout, stderr: "f10: no kind\n" }, true)).toEqual(["f10: no kind", "FT-1 is closed: opened a discussion instead"]);
  });
  it("leaves a batch's own lines out, which the answer says already", () => {
    expect(notesOf({ stdout: "batch 4 started: f10 start FT-1\nlog: /x\n", stderr: "" })).toEqual([]);
    expect(notesOf(undefined, true)).toEqual([]);
  });
});
