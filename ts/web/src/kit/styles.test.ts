import { readdirSync, readFileSync } from "node:fs";
import { join, relative } from "node:path";
import { expect, it } from "vitest";

import { contrast } from "../custom/contrast";

const src = join(import.meta.dirname, "..");
// the eval report and the lab are pages of their own, with sheets of their own
const APART = ["report", "lab"];
const files = readdirSync(src, { recursive: true, encoding: "utf8" }).filter((f) => !APART.includes(f.split(/[\\/]/)[0]));
const read = (f: string) => readFileSync(join(src, f), "utf8").replace(/\/\*[\s\S]*?\*\//g, "");
const LITERAL = /#[0-9a-f]{3,8}\b|\b(rgb|hsl|oklch)a?\(/i;

// A later skin is a set of tokens, so nothing here may name a colour, a font or a radius of its own.
it("takes every colour, font and radius from a token", () => {
  const sheets = files.filter((f) => f.endsWith(".css"));
  expect(sheets.length).toBeGreaterThan(50);
  for (const f of sheets) {
    const own: string[] = [];
    for (const [, prop, value] of read(f).matchAll(/([\w-]+):\s*([^;{}]+);/g)) {
      // the base sheet is where a token the design leaves open gets its value
      if (f === "base.css" && prop.startsWith("--")) continue;
      const literal =
        LITERAL.test(value) ||
        (/color$|^background$|^border|^outline$/.test(prop) && /\b(white|black|red|green|blue|gr[ae]y|yellow)\b/.test(value)) ||
        (/^font(-family)?$/.test(prop) && !/^(var\(|inherit)/.test(value)) ||
        (/radius$/.test(prop) && /[1-9]\d*(px|rem|%)/.test(value));
      if (literal) own.push(`${prop}: ${value}`);
      // yellow means the reader's own move, and is a fill
      if (prop === "color" && value === "var(--accent)") own.push(`${prop}: ${value}`);
    }
    expect(own, f).toEqual([]);
    expect(read(f), f).not.toContain("prefers-color-scheme");
  }
});

it("draws no colour of its own in a component", () => {
  const parts = files.filter((f) => /\.tsx$/.test(f) && !/\.test\./.test(f));
  expect(parts.length).toBeGreaterThan(60);
  for (const f of parts) {
    const lines = read(f)
      .split("\n")
      .filter((l) => LITERAL.test(l));
    // white is measured there against a project's accent, and a part that draws reads the token
    expect(lines.filter((l) => !(relative("custom", f) === "theme.tsx" && l.includes("accent"))), f).toEqual([]);
  }
});

const tokens = readFileSync(join(src, "../../../docs/design-system/tokens.css"), "utf8");
const setOf = (theme: string) => {
  const block = new RegExp(`\\[data-theme="${theme}"\\] \\{([^}]*)\\}`).exec(tokens)![1];
  return Object.fromEntries([...block.matchAll(/--([\w-]+): (#[0-9a-f]{6});/g)].map((m) => [m[1], m[2]]));
};

it.each(["light", "dark"])("keeps words and edges readable in %s", (theme) => {
  const t = setOf(theme);
  const low = (words: string[], grounds: string[], least: number) =>
    words.flatMap((w) => grounds.filter((g) => !(contrast(t[w], t[g])! >= least)).map((g) => `${w} on ${g}`));

  expect(low(["text", "muted", "agent", "ok", "warn", "bad", "merged"], ["bg", "surface", "stripe"], 4.5)).toEqual([]);
  // red is left out: no part draws it on a picked row or a list's head
  expect(low(["text", "muted", "agent", "ok", "warn", "merged"], ["raised"], 4.5)).toEqual([]);
  expect(low(["accent-text"], ["accent"], 4.5)).toEqual([]);
  expect(low(["frame-text"], ["frame"], 4.5)).toEqual([]);
  expect(low(["line-strong", "focus"], ["bg", "surface", "stripe"], 3)).toEqual([]);
});
