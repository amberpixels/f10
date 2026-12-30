/** A Pair is colours drawn on grounds, with the contrast each has to hold there. */
export type Pair = { colours: string[]; grounds: string[]; least: number };

/** Every colour the design draws on another, with the least contrast between them: 4.5 for words, 3 for an edge. */
export const PAIRS: Pair[] = [
  { colours: ["text", "muted", "agent", "ok", "warn", "bad", "merged"], grounds: ["bg", "surface", "stripe"], least: 4.5 },
  // red is left out: no part draws it on a picked row or a list's head
  { colours: ["text", "muted", "agent", "ok", "warn", "merged"], grounds: ["raised"], least: 4.5 },
  { colours: ["accent-text"], grounds: ["accent"], least: 4.5 },
  { colours: ["frame-text"], grounds: ["frame"], least: 4.5 },
  { colours: ["line-strong", "focus"], grounds: ["bg", "surface", "stripe"], least: 3 },
];
