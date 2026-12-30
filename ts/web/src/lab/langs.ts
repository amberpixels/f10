// Stands in for shiki/langs (aliased in lab.vite.config.ts): the grammars the
// lab highlights. Shiki's own map makes every grammar a chunk of the build,
// which every binary embeds, so the lab carries only these and shows the rest as
// plain text. A grammar here is one import line.

type Loader = () => Promise<{ default: unknown }>;

const go: Loader = () => import("@shikijs/langs/go");
const ts: Loader = () => import("@shikijs/langs/typescript");
const tsx: Loader = () => import("@shikijs/langs/tsx");
const js: Loader = () => import("@shikijs/langs/javascript");
const jsx: Loader = () => import("@shikijs/langs/jsx");
const json: Loader = () => import("@shikijs/langs/json");
const jsonl: Loader = () => import("@shikijs/langs/jsonl");
const md: Loader = () => import("@shikijs/langs/markdown");
const yaml: Loader = () => import("@shikijs/langs/yaml");
const toml: Loader = () => import("@shikijs/langs/toml");
const sh: Loader = () => import("@shikijs/langs/shellscript");
const css: Loader = () => import("@shikijs/langs/css");
const html: Loader = () => import("@shikijs/langs/html");

const python: Loader = () => import("@shikijs/langs/python");
const diff: Loader = () => import("@shikijs/langs/diff");
const sql: Loader = () => import("@shikijs/langs/sql");
const makefile: Loader = () => import("@shikijs/langs/make");

/** By the names Pierre's extension map gives, aliases included. */
export const bundledLanguages: Record<string, Loader> = {
  go,
  typescript: ts,
  ts,
  tsx,
  javascript: js,
  js,
  jsx,
  json,
  jsonl,
  markdown: md,
  md,
  yaml,
  yml: yaml,
  toml,
  shellscript: sh,
  bash: sh,
  sh,
  shell: sh,
  zsh: sh,
  css,
  html,

  python,
  diff,
  sql,
  makefile,
  make: makefile,
};
