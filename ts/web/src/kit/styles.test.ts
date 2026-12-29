import { readdirSync, readFileSync } from "node:fs";
import { basename, join } from "node:path";
import { expect, it } from "vitest";

const sheets = ["../kit", "../task", "../shell", "../agents", "../services", "../views", "../today"].flatMap((dir) => {
  const at = join(import.meta.dirname, dir);
  return readdirSync(at)
    // the old timeline keeps its own colours until its successor replaces it
    .filter((f) => f.endsWith(".css") && f !== "timeline.css")
    .map((f) => join(at, f));
});

// A later skin is a set of tokens, so nothing here may name a colour, a font or a radius of its own.
it("takes every colour, font and radius from a token", () => {
  expect(sheets.length).toBeGreaterThan(33);
  for (const f of sheets) {
    const css = readFileSync(f, "utf8").replace(/\/\*[\s\S]*?\*\//g, "");
    const own: string[] = [];
    for (const [, prop, value] of css.matchAll(/([\w-]+):\s*([^;{}]+);/g)) {
      const literal =
        /#[0-9a-f]{3,8}\b|\b(rgb|hsl|oklch)a?\(/i.test(value) ||
        (/color$|^background$|^border|^outline$/.test(prop) && /\b(white|black|red|green|blue|gr[ae]y|yellow)\b/.test(value)) ||
        (/^font(-family)?$/.test(prop) && !/^(var\(|inherit)/.test(value)) ||
        (/radius$/.test(prop) && /[1-9]\d*(px|rem|%)/.test(value));
      if (literal) own.push(`${prop}: ${value}`);
    }
    // the veil behind a side panel has no token in the design
    expect(own, f).toEqual(basename(f) === "sidepanel.css" ? ["background: rgb(12 35 36 / 0.45)", "background: rgb(20 21 28 / 0.55)"] : []);
  }
});
