import { expect, it } from "vitest";

import { forTracker, markdownTitle, onTracker } from "./mention";

const url = "https://github.com/acme/widgets/issues/12";

it.each([
  ["Sort the list", "Sort the list"],
  ["Mention a task with @ in a field", "Mention a task with @ in a field"],
  ["Fix @media rules", "Fix `@media` rules"],
  ["fix(@acme/ui): drop it", "fix(`@acme/ui`): drop it"],
  ["Bump `@types/node`", "Bump `@types/node`"],
  ["Write to me@example.com", "Write to me@example.com"],
  ["A [draft] of *this* `", "A \\[draft\\] of \\*this\\* \\`"],
  ["one\ntwo", "one two"],
])("writes the title %s for markdown", (title, want) => expect(markdownTitle(title)).toBe(want));

it("links a task that has an address, and names one that has none", () => {
  expect(forTracker({ id: "FT-12", title: "Sort", url })).toBe(`[FT-12: Sort](${url})`);
  expect(forTracker({ id: "FT-12", title: "Sort", url: "https://a.example/x_(1)" })).toBe("[FT-12: Sort](https://a.example/x_%281%29)");
  expect(forTracker({ id: "FT-12", title: "Sort @me", url: "/tasks/12.md" })).toBe("FT-12: Sort `@me`");
});

it("knows a task of this machine alone", () => {
  expect(onTracker({ id: "FT-T12" })).toBe(false);
  expect(onTracker({ id: "FT-12" })).toBe(true);
});
