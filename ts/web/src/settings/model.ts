import type { Setting, SettingEntry, SettingFallback, SettingOrigin, Settings, SettingsPace, SettingsProblem } from "../../../gen/f10/v1/projects_pb";
import { matches, type Option } from "../kit/options";
import { cap } from "../task/progress";

/** baseName is a path's last part. */
export const baseName = (path: string) => path.split("/").pop() ?? path;

/** isSet says somebody wrote the value in a file. */
export const isSet = (s: { origin?: SettingOrigin }) => !!s.origin?.set;

/** originWords says where a value comes from: the file and whose it is, or how f10 came to it. */
export function originWords(o: SettingOrigin | undefined): string {
  if (!o?.set) return o?.text ?? "";
  if (!o.file) return o.layer === "edition" ? "the edition" : o.text;
  const whose = o.layer === "user" ? "yours, for every project" : o.layer;
  return whose ? `${baseName(o.file)} (${whose})` : baseName(o.file);
}

/** problemsOf is every problem once: a file's own can also be among those that stop commands. */
export function problemsOf(s: Settings): SettingsProblem[] {
  const out: SettingsProblem[] = [];
  const same = (a: SettingsProblem) => (b: SettingsProblem) => a.message === b.message && baseName(a.file) === baseName(b.file);
  for (const p of [...s.problems, ...s.machine.flatMap((f) => f.problems)]) {
    if (!out.some(same(p))) out.push(p);
  }
  return out;
}

/** listOf is a value of several as its parts. A list of none is written []. */
export function listOf(value: string): string[] {
  const inner = value.trim().replace(/^\[([\s\S]*)\]$/, "$1");
  return inner.split(",").map((x) => x.trim()).filter(Boolean);
}

/** optionsOf is an entry's choices in words, without those that stand for the whole value. */
export function optionsOf(e: SettingEntry): Option[] {
  const words = new Map(e.words.map((w) => [w.value, w]));
  return (e.kind?.choices ?? [])
    .filter((value) => !e.kind?.alone.includes(value))
    .map((value) => ({ value, label: words.get(value)?.label || value, hint: words.get(value)?.line || undefined }));
}

/** inWords is a value of an entry as a person reads it. */
function inWords(e: SettingEntry, value: string): string {
  const words = new Map(e.words.map((w) => [w.value, w.label]));
  if (e.kind?.name === "switch") return value === "on" ? "on" : "off";
  if (e.kind?.name === "choices") return listOf(value).map((v) => words.get(v) ?? v).join(", ") || "none";
  return words.get(value) ?? value;
}

/** backTo names what a reset brings back, and whose it is where it is somebody's. */
export function backTo(e: SettingEntry, f: SettingFallback): string {
  const what = f.value ? inWords(e, f.value) : f.note || "nothing";
  if (f.origin?.layer === "user") return `${what}, your default`;
  return f.origin?.layer === "edition" ? `${what}, the edition's` : what;
}

/** mayReset says a reset would change what applies. */
export const mayReset = (e: SettingEntry) => !!e.fallback && (e.fallback.value !== e.value || e.fallback.value === "");

/** found says a setting answers what is looked for, by its name or what it says of itself. */
export const found = (e: SettingEntry, query: string) => matches(`${e.label} ${e.about} ${e.name} ${e.group} ${e.words.map((w) => w.label).join(" ")}`, query);

const builtIn = (p: SettingsPace) => [p.origin, ...p.changes.map((c) => c.origin)].some((o) => o?.text === "built-in");

/**
 * pacesFor is the speeds an entry may take. The person's own default runs in
 * every project, so it is offered none that this project alone has.
 */
export function pacesFor(s: Settings, e: SettingEntry): Option[] {
  const own = s.machine.flatMap((f) => f.settings.map((x) => x.key.split("."))).filter(([top]) => top === "paces").map(([, name]) => name);
  const offered = s.paces.filter((p) => !e.person || builtIn(p) || own.includes(p.name));
  const out: Option[] = offered.map((p) => ({ value: p.name, label: cap(p.name), hint: doesOf(p) }));
  return e.value && !out.some((o) => o.value === e.value) ? [...out, { value: e.value, hint: "No speed has this name here" }] : out;
}

/** pickFlow is the flows a start may name, each with when a task takes it and its steps. The first leaves it to the project, whose rules can pick another than the default one. */
export function pickFlow(s: Settings, named: string): Option[] {
  const out: Option[] = s.flows.map((f) => ({ value: f.name, label: f.name, hint: [f.steps.length > 0 && `Runs ${f.steps.join(", ")}.`, ...f.taken].filter(Boolean).join(" ") }));
  return withNamed([{ value: "", label: "Project default", hint: "The project's rules pick the flow" }, ...out], named, "flow");
}

/** pickPace is the speeds a start may name. The first leaves it to the project, and says which it takes. */
export function pickPace(s: Settings, named: string): Option[] {
  const usual = s.paces.find((p) => p.default);
  const first = { value: "", label: usual ? `Default, ${usual.name}` : "Default", hint: usual ? doesOf(usual) : undefined };
  return withNamed([first, ...s.paces.filter((p) => p !== usual || p.name === named).map((p) => ({ value: p.name, label: cap(p.name), hint: doesOf(p) }))], named, "pace");
}

/** withNamed keeps a name the settings do not have, such as one an address gave: the daemon decides on it. */
const withNamed = (all: Option[], named: string, what: string): Option[] =>
  all.some((o) => o.value === named) ? all : [...all, { value: named, label: named, hint: `No ${what} has this name here` }];

/** doesOf is what a speed changes, in a line. */
function doesOf(p: SettingsPace): string {
  const skips = p.changes.filter((c) => c.value === "off").map((c) => c.key);
  const tunes = p.changes.filter((c) => c.value !== "off").map((c) => (c.withheld ? c.key : `${c.key}: ${c.value}`));
  const all = [skips.length ? `skips ${skips.join(", ")}` : "", ...tunes].filter(Boolean).join("; ");
  return all ? cap(all) : "Every step as the flow says";
}

/** The settings Advanced draws in a way of their own. */
const DRAWN = ["paces", "ceiling"];

/** drawn says an entry has a picture of its own in Advanced. */
export const drawn = (e: SettingEntry) => DRAWN.includes(e.name);

/** underKey is the settings at key and below it. */
export const underKey = (list: Setting[], key: string) => list.filter((x) => x.key === key || x.key.startsWith(`${key}.`));

/**
 * writtenOf is what the files say of an entry that has no control. It comes
 * from the lists f10 config prints, which hold what another device may read.
 */
export function writtenOf(s: Settings, e: SettingEntry): Setting[] {
  const own = new Set(s.entries.filter((x) => x !== e && x.person === e.person).map((x) => x.name));
  const list = e.person ? s.machine.flatMap((f) => f.settings.map((x) => ({ f: f.name, x }))) : s.project.map((x) => ({ f: "", x }));
  // a person's setting is named after its file where its key alone says little
  const [file, ...rest] = e.name.split(".");
  const inFile = e.person && rest.length > 0 && list.some(({ f }) => f === `${file}.md`);
  const rows = inFile ? underKey(list.filter(({ f }) => f === `${file}.md`).map(({ x }) => x), rest.join(".")) : underKey(list.map(({ x }) => x), e.name);
  return rows.filter((x) => isSet(x) && !own.has(x.key) && (e.person || x.origin?.layer !== "user"));
}
