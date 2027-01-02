import { create } from "@bufbuild/protobuf";
import { describe, expect, it, vi } from "vitest";

import { timestampFromDate } from "@bufbuild/protobuf/wkt";

import { BoardFreshness, BoardSchema, BoardView, SourceSchema } from "../../../gen/f10/v1/board_pb";
import { PhaseStatus, RunSchema, RunStatusSchema } from "../../../gen/f10/v1/runs_pb";
import { startOfToday } from "../format";
import { loadBoard, staleLine } from "./Board";
import { runState } from "./runs";

type RunInit = { task?: string; root: string; ask?: string; skill?: string; at?: number; ship?: PhaseStatus; note?: string };

const run = (r: RunInit) =>
  create(RunStatusSchema, {
    run: create(RunSchema, {
      task: r.task ?? "",
      root: r.root,
      ask: r.ask ?? "",
      skill: r.skill ?? "",
      note: r.note ?? "",
      session: `${r.task ?? r.skill}-${r.at ?? 0}`,
      capture: PhaseStatus.DONE,
      plan: PhaseStatus.DONE,
      ship: r.ship ?? PhaseStatus.RUNNING,
      updated: timestampFromDate(new Date(Date.UTC(2026, 11, 17, r.at ?? 0))),
    }),
  });

describe("runState", () => {
  it("reads an ask, a halt, a running phase and a finish", () => {
    expect(runState(run({ task: "A", root: "/c/p", ask: "1. go? [yes]" }))).toBe("waiting");
    expect(runState(run({ task: "A", root: "/c/p", ship: PhaseStatus.FAILED }))).toBe("stopped");
    expect(runState(run({ task: "A", root: "/c/p", note: "waiting on review" }))).toBe("stopped");
    expect(runState(run({ task: "A", root: "/c/p" }))).toBe("running");
    expect(runState(run({ task: "A", root: "/c/p", ship: PhaseStatus.DONE }))).toBe("done");
  });
});

describe("loadBoard", () => {
  const boardOf = (key: string) => create(BoardSchema, { rows: [{ key }] });
  const saved = boardOf("saved");
  const full = boardOf("full");

  it("shows the saved board, then the full read in its place", async () => {
    const asked: (BoardFreshness | undefined)[] = [];
    const shown: [string | undefined, boolean][] = [];
    await loadBoard(
      async (req) => {
        asked.push(req.freshness);
        return req.freshness === BoardFreshness.SAVED ? { board: saved, saved: true } : { board: full };
      },
      "p",
      BoardView.STATE,
      (b, refreshing) => shown.push([b?.rows[0]?.key, refreshing]),
    );
    expect(asked).toEqual([BoardFreshness.SAVED, undefined]);
    expect(shown).toEqual([
      ["saved", true],
      ["full", false],
    ]);
  });

  it("keeps the saved board when the refresh fails", async () => {
    const shown: (string | undefined)[] = [];
    const load = loadBoard(
      async (req) => {
        if (req.freshness !== BoardFreshness.SAVED) throw new Error("host down");
        return { board: saved, saved: true };
      },
      "p",
      BoardView.STATE,
      (b) => shown.push(b?.rows[0]?.key),
    );
    await expect(load).rejects.toThrow("host down");
    expect(shown).toEqual(["saved"]);
  });

  it("reads once when nothing was saved, however long that read took", async () => {
    const get = vi.fn(async () => ({ board: full, saved: false }));
    const shown: [string | undefined, boolean][] = [];
    await loadBoard(get, "p", BoardView.STATE, (b, refreshing) => shown.push([b?.rows[0]?.key, refreshing]));
    expect(get).toHaveBeenCalledTimes(1);
    expect(shown).toEqual([["full", false]]);
  });

  it("reads the changes the same way", async () => {
    const get = vi.fn(async (req: { freshness?: BoardFreshness }) => (req.freshness ? { board: saved, saved: true } : { board: full }));
    await loadBoard(get, "p", BoardView.CHANGES, () => {});
    expect(get.mock.calls.map(([req]) => req)).toEqual([
      { project: "p", view: BoardView.CHANGES, freshness: BoardFreshness.SAVED },
      { project: "p", view: BoardView.CHANGES },
    ]);
  });

  it("says a failed source shows what it read earlier", () => {
    const s = create(SourceSchema, {
      name: "host",
      error: "HTTP 502",
      stale: true,
      readAt: timestampFromDate(new Date(Date.now() - 5 * 60_000)),
    });
    expect(staleLine(s)).toBe("The host was not read: HTTP 502. Showing what it said 5 min ago. Reload the page to read it again.");
    expect(staleLine(create(SourceSchema, { name: "host", error: "HTTP 502" }))).toBe("The host was not read: HTTP 502. Reload the page to read it again.");
    expect(staleLine(create(SourceSchema, { name: "local", error: "no git" }))).toBe("The checkout was not read: no git.");
  });
});

describe("startOfToday", () => {
  it("is local midnight of the same day", () => {
    const d = startOfToday(new Date(2026, 11, 17, 8, 41, 5));
    expect([d.getFullYear(), d.getMonth(), d.getDate(), d.getHours(), d.getMinutes()]).toEqual([2026, 11, 17, 0, 0]);
  });
});
