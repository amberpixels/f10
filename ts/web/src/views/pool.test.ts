import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";

import { PrRefSchema, ProgressSchema } from "../../../gen/f10/v1/board_pb";
import { DayCandidateSchema } from "../../../gen/f10/v1/day_pb";
import { type Filter, filtered, groupsOf, idOf, keep, keeps, reasonOf, wantsAll, withKept } from "./pool";

type Init = Exclude<MessageInitShape<typeof DayCandidateSchema>, { $typeName: string }>;

const c = (id: string, rule: string, text: string, o: Init = {}) => create(DayCandidateSchema, { task: { id }, why: { rule, text }, ...o });

const ids = (rows: { task?: { id: string } }[]) => rows.map((r) => r.task!.id);

describe("the filters", () => {
  const open = c("A-1", "open request", "open PR", { pr: create(PrRefSchema, { number: 1, state: "open" }) });
  // its earlier part merged, and nothing is open now
  const merged = c("A-2", "started", "in progress", { priority: "high", pr: create(PrRefSchema, { number: 2, state: "merged" }) });
  const follow = c("A-3", "related", "comes after High tide", { priority: "urgent", why: { rule: "related", text: "comes after High tide", relation: "follow-up of" } });
  const waits = c("A-4", "related", "follow-up of High tide", { priority: "low", why: { rule: "related", text: "follow-up of High tide", relation: "waits for" } });

  it("keep what their names say", () => {
    const by = (f: Filter) => ids([open, merged, follow, waits].filter((x) => keeps(f, x)));
    expect(by("all")).toEqual(["A-1", "A-2", "A-3", "A-4"]);
    expect(by("pr")).toEqual(["A-1"]);
    expect(by("high")).toEqual(["A-2", "A-3"]);
    expect(by("follow")).toEqual(["A-3"]);
  });

  it("ask the server only past the pool's limit, and never beside a search", () => {
    expect(wantsAll("high", "", 0)).toBe(false);
    expect(wantsAll("high", "tide", 4)).toBe(false);
    expect(wantsAll("all", "", 4)).toBe(false);
    for (const f of ["pr", "high", "follow"] as const) expect(wantsAll(f, "", 4)).toBe(true);
  });

  it("list the pool's rows, then what lies past the limit, with no hidden task and none twice", () => {
    const past = [
      c("A-9", "backlog", "backlog", { priority: "urgent" }),
      follow,
      c("A-8", "backlog", "backlog", { priority: "high" }),
      c("A-7", "backlog", "backlog", { priority: "high", hidden: true }),
      waits,
    ];
    expect(ids(filtered("high", [open, merged, follow], past))).toEqual(["A-2", "A-3", "A-9", "A-8"]);
    // a hidden task that a typed search found stays
    expect(ids(filtered("all", [c("A-7", "backlog", "backlog", { hidden: true })]))).toEqual(["A-7"]);
  });
});

describe("the groups", () => {
  it("tell what has begun from what has not", () => {
    const at = (id: string, step: string) => c(id, "started", "in progress", { progress: create(ProgressSchema, { step }) });
    const rows = [at("A-1", "ready"), at("A-2", "idea"), at("A-3", "planned"), c("A-4", "backlog", "backlog"), c("A-5", "open request", "open PR")];
    expect(groupsOf(rows).map((g) => [g.name, ...ids(g.rows)])).toEqual([
      ["Already started", "A-1", "A-3", "A-5"],
      ["Not started", "A-2", "A-4"],
    ]);
    expect(groupsOf([rows[3]]).map((g) => g.name)).toEqual(["Not started"]);
  });
});

describe("a reason", () => {
  it("is left out where the row says it already", () => {
    for (const rule of ["open request", "started", "backlog", "removed", "put off"]) expect(reasonOf(c("A-1", rule, "any words"))).toBe("");
    expect(reasonOf(c("A-1", "", "", { why: { rule: "open request", text: "any words", takenOver: true } }))).toBe("taken over");
    expect(reasonOf(c("A-1", "related", "waits for High tide", { why: { rule: "related", text: "any words", relation: "waits for", related: { id: "A-2" } } }))).toBe("waits for");
    // a newer server's reason is shown as it came
    expect(reasonOf(c("A-1", "new", "due this week"))).toBe("due this week");
  });
});

describe("an added task", () => {
  const rows = ["A-1", "A-2", "A-3", "A-4"].map((id) => c(id, "backlog", "backlog"));
  const left = (...gone: string[]) => rows.filter((r) => !gone.includes(idOf(r)));

  it("stands where it stood, in whatever order they were added", () => {
    let kept = keep([], rows, ["a-3"]);
    expect(ids(withKept(left("A-3"), kept))).toEqual(["A-1", "A-2", "A-3", "A-4"]);
    kept = keep(kept, withKept(left("A-3"), kept), ["A-2"]);
    expect(ids(withKept(left("A-2", "A-3"), kept))).toEqual(["A-1", "A-2", "A-3", "A-4"]);
    kept = keep(kept, rows, ["A-1"]);
    expect(ids(withKept(left("A-1", "A-2", "A-3"), kept))).toEqual(["A-1", "A-2", "A-3", "A-4"]);
  });

  it("is not drawn twice, and one that no row held is not kept", () => {
    expect(ids(withKept(rows, keep([], rows, ["A-3"])))).toEqual(["A-1", "A-2", "A-3", "A-4"]);
    expect(keep([], rows, ["A-9"])).toEqual([]);
  });
});
