import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";

import { ProgressSchema } from "../../../gen/f10/v1/board_pb";
import { DaySchema, DayTaskSchema, DayTaskState } from "../../../gen/f10/v1/day_pb";
import { TaskRefSchema } from "../../../gen/f10/v1/tasks_pb";
import { columnsOf, isTight, type Item, itemsOf, moveWords, type Size, sizeWords, stepsOf, stopsOf, widthOf } from "./order";

const ref = (id: string) => create(TaskRefSchema, { id });
const task = (id: string, o: MessageInitShape<typeof DayTaskSchema> = {}) => create(DayTaskSchema, { task: ref(id), state: DayTaskState.PLANNED, ...o });

/** items reads "A", "B<A" for B after A, "B<A+C" for after both and "!B" for one that ships alone. */
const items = (text: string): Item[] =>
  itemsOf(
    create(DaySchema, {
      tasks: text.split(" ").map((w) => {
        const [id, after] = w.replace("!", "").split("<");
        return task(id, { alone: w.startsWith("!"), after: after?.split("+").map(ref) });
      }),
    }),
  );

const sized = (sizes: string): Item[] => sizes.split(" ").map((size, i) => ({ ...items("A")[0], id: `T${i}`, n: i + 1, size: size as Size, known: true }));

describe("itemsOf", () => {
  it("numbers the planned tasks alone, by the Day's order", () => {
    const day = create(DaySchema, {
      next: "C",
      tasks: [task("A", { state: DayTaskState.FINISHED }), task("B"), task("C", { progress: create(ProgressSchema, { mover: "agent" }) }), task("D", { state: DayTaskState.CLOSED })],
    });
    expect(itemsOf(day).map((x) => [x.id, x.n, x.side, x.next])).toEqual([
      ["B", 1, "none", false],
      ["C", 2, "agent", true],
    ]);
  });

  it("takes a move that names nobody for the reader's, as the list does", () => {
    const [x] = itemsOf(create(DaySchema, { tasks: [task("A", { progress: create(ProgressSchema, { mover: "person", move: "start it" }) })] }));
    expect(x.side).toBe("you");
    expect(moveWords(x.task)).toBe("You: start it");
  });

  it("draws the size a task has, and medium for one not known", () => {
    const day = create(DaySchema, { tasks: [task("A", { additions: 9000 }), ...["small", "medium", "large", "very large"].map((size) => task(size, { size })), task("F", { size: "huge" })] });
    expect(itemsOf(day).map((x) => [x.size, sizeWords(x)])).toEqual([
      ["M", "Size not known"],
      ["S", "Small"],
      ["M", "Medium"],
      ["L", "Large"],
      ["XL", "Very large"],
      ["M", "Size not known"],
    ]);
  });
});

it.each([
  [undefined, "No move known"],
  [{ step: "idea", move: "nobody looked at it" }, "Nobody looked at it"],
  [{ mover: "agent" }, "Agent"],
  [{ mover: "agent", move: "at review" }, "Agent: at review"],
  [{ mover: "person", who: "Mara", move: "approve it" }, "Mara: approve it"],
  [{ mover: "blocked", move: "waits for FT-1" }, "Blocked: waits for FT-1"],
])("says the move of %o as %s", (progress, words) => {
  expect(moveWords(task("A", { progress }))).toBe(words);
});

describe("stepsOf", () => {
  it.each([
    ["one task", "A", ["First: A"]],
    ["nothing waits", "A B C", ["Can go together: A B C"]],
    ["one waits for the step before", "A B C<A D", ["Can go together: A B", "After 1: C D"]],
    ["a chain", "A B<A C<B", ["First: A", "After 1: B", "After 2: C"]],
    ["ids in another case", "ab-1 AB-2<AB-1", ["First: ab-1", "After 1: AB-2"]],
    ["it waits for two", "A B C<A+B", ["Can go together: A B", "After 1 and 2: C"]],
    ["it waits for three", "A B C D<C+A+B", ["Can go together: A B C", "After 1, 2 and 3: D"]],
    ["two of a step wait for different ones", "A B C<A D<B", ["Can go together: A B", "After 1 and 2: C D"]],
    ["a later one of the step waits, its first does not", "!A B C<A", ["Ships alone: A", "After 1: B C"]],
    ["it waits for one two steps back", "A B<A C<A", ["First: A", "After 1: B C"]],
    ["what it waits for landed long before", "A B<A C<B D<A", ["First: A", "After 1: B", "After 2: C D"]],
    ["it waits for one that is not in the Day", "A B<X", ["Can go together: A B"]],
    ["it names itself", "A B<B", ["Can go together: A B"]],
    ["one ships alone", "A !B C", ["First: A", "Ships alone: B", "Then: C"]],
    ["several after one that ships alone", "!A B C", ["Ships alone: A", "Then, together: B C"]],
    ["two that ship alone", "!A !B", ["Ships alone: A", "Ships alone: B"]],
    ["one ships alone and waits", "A !B<A C<B", ["First: A", "Ships alone: B", "After 2: C"]],
    ["a hand order puts it before what it waits for", "B<C C", ["Waits for 2: B", "Then: C"]],
    ["the same with a task ahead", "A B<C C", ["First: A", "Waits for 3: B", "Then: C"]],
    ["it waits for two later ones", "A<B+C B C", ["Waits for 2 and 3: A", "Then, together: B C"]],
    ["a circle", "A<B B<A", ["Waits for 2: A", "After 1: B"]],
  ])("%s", (_, day, steps) => {
    expect(stepsOf(items(day)).map((s) => `${s.name}: ${s.items.map((x) => x.id).join(" ")}`)).toEqual(steps);
  });

  it("has no step for no task", () => expect(stepsOf([])).toEqual([]));
});

describe("columnsOf", () => {
  const drawn = (sizes: string, tight = false) => columnsOf(sized(sizes), tight).map((c) => c.items.map((x) => x.size).join("") + (c.wide ? " wide" : ""));

  it.each([
    ["S S S S", ["SSS", "S"]],
    ["M M M", ["MM", "M"]],
    ["L L", ["L", "L"]],
    ["XL", ["XL wide"]],
    ["S M", ["SM"]],
    ["S M S", ["SM", "S"]],
    ["S S M", ["SS", "M"]],
    ["L S S M XL S", ["L", "SS", "M", "XL wide", "S"]],
  ])("packs %s", (sizes, columns) => expect(drawn(sizes)).toEqual(columns));

  it("draws a medium one as small on a tight day, and no other", () => {
    expect(drawn("M M M S L", true)).toEqual(["MMM", "S", "L"]);
  });

  it("counts a very large one as two", () => expect(widthOf(columnsOf(sized("L XL S")))).toBe(4));

  it("is tight past eight columns, over all steps", () => {
    const step = (sizes: string) => ({ name: "", items: sized(sizes) });
    expect(isTight([step("L L L L"), step("XL XL")])).toBe(false);
    expect(isTight([step("L L L L"), step("XL XL"), step("S")])).toBe(true);
    expect(isTight([step(Array(16).fill("M").join(" "))])).toBe(false);
    expect(isTight([step(Array(17).fill("M").join(" "))])).toBe(true);
  });
});

describe("stopsOf", () => {
  const stops = (sizes: string) => stopsOf(sized(sizes)).stops.map((s) => s.length);

  it.each([
    ["S", [1]],
    ["S S S", [3]],
    ["S S S S", [3, 1]],
    ["S S S S S S S", [3, 3, 1]],
    ["S M S S L", [1, 1, 2, 1]],
    ["M M", [1, 1]],
  ])("lets small neighbours share: %s", (sizes, counts) => expect(stops(sizes)).toEqual(counts));

  it("is brief past nine stops, however many tasks they hold", () => {
    const m = (n: number) => Array(n).fill("M").join(" ");
    expect(stopsOf(sized(m(9))).brief).toBe(false);
    expect(stopsOf(sized(`${m(8)} S S S`)).brief).toBe(false);
    expect(stopsOf(sized(m(10))).brief).toBe(true);
  });
});
