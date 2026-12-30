import { describe, expect, it } from "vitest";

import { inFence, mentionAt } from "./mention";

/** The | is the cursor. */
const at = (marked: string) => {
  const i = marked.indexOf("|");
  return mentionAt(marked.replace("|", ""), i)?.query ?? null;
};

describe("mentionAt", () => {
  it.each([
    ["@side|", "side"],
    ["ask @side pan|", "side pan"],
    ["(@side|", "side"],
    ["see\n@side|", "side"],
    ["@side| now", "side"],
    ["@side|, now", "side"],
    ["@one @two|", "two"],
    ["@one me@two|", "one me@two"],
    ["@панель бік|", "панель бік"],
    ["@12|", "12"],
    ["@a b c d|", "a b c d"],
    ["@side |", "side "],
  ])("finds one in %s", (text, query) => expect(at(text)).toBe(query));

  it.each([
    "|@side", "@|", "@ side|", "me@example.com|", "@a b c d |", "@a b c d e|", "@side  pan|", "@side\npan|", "@si|de",
    "@docs/web.md|", "@preact/signals is|", "side|", "|", "`@side|",
  ])("finds none in %s", (text) => expect(at(text)).toBeNull());

  it("allows a slash after the first word", () => expect(at("@side a/b|")).toBe("side a/b"));
});

it("knows a fenced block", () => {
  const text = "a\n```ts\n@dec\n```\n@side";
  expect(inFence(text, text.indexOf("@dec"))).toBe(true);
  expect(inFence(text, text.indexOf("@side"))).toBe(false);
});
