import base from "../base.css?raw";
import design from "../../../../docs/design-system/tokens.json";
import { sheets } from "./texts";

/** A Token is a value every sheet reads by name, with what it is for. */
export type Token = { name: string; role: string };

const plain = (list: { name: string; usage: string }[]): Token[] => list.map((t) => ({ name: t.name, role: t.usage }));

/** The colours base.css adds to the design's own: those its schemes set, and those with a comment of their own. */
const added: Token[] = [...base.matchAll(/(?:\/\*([^*]*)\*\/\s*)?--([\w-]+):\s*(?:#|rgb)/g)]
  .map((m) => ({ name: m[2], role: (m[1] ?? "").trim().replace(/^./, (c) => c.toUpperCase()) }))
  .filter((t, i, all) => all.findIndex((x) => x.name === t.name) === i);

export const colours: Token[] = [...plain(design.color.tokens), ...added];
export const spaces = plain(design.spacing.tokens);
export const radii = plain(design.radius.tokens);
export const shadows = plain(design.shadow.tokens);

/** A Style is a class of text. sample is words that show it at work. */
export type Style = Token & { sample: string };
export const styles: { name: string; styles: Style[] }[] = design.type.groups.map((g) => ({
  name: g.name,
  styles: g.styles.map((s) => ({ name: s.name, role: s.usage, sample: ("sample" in s && s.sample) || s.usage })),
}));
export const families: Token[] = Object.keys(design.type.families).map((name) => ({ name: `font-${name}`, role: name === "mono" ? "What a machine wrote" : "Everything else" }));

/** Where each token is shown. */
const PAGES: [string, string[]][] = [
  ["colour", colours.map((t) => t.name)],
  ["type", [...families.map((t) => t.name), "font-heading", ...styles.flatMap((g) => g.styles.map((s) => `text-${s.name}`))]],
  ["spacing", spaces.map((t) => t.name)],
  ["shape", [...radii, ...shadows].map((t) => t.name)],
];

/** pageOf is the foundation page a token is on, "" for a property that is no token. */
export const pageOf = (token: string) => PAGES.find(([, names]) => names.includes(token))?.[0] ?? "";

/** tokensOf is the tokens the sheets read, in the order of their pages. */
export function tokensOf(names: string[]): string[] {
  const read = new Set(names.flatMap((n) => [...(sheets[n] ?? "").matchAll(/var\(--([\w-]+)/g)].map((m) => m[1])));
  return PAGES.flatMap(([, all]) => all).filter((t) => read.has(t));
}
