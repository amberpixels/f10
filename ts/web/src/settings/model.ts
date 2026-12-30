import type { Setting, SettingOrigin, Settings, SettingsProblem } from "../../../gen/f10/v1/projects_pb";

/** The settings the page draws in their own way, not as a row. */
const DRAWN = /^(flows|pace|paces\..*|ceiling\..*)$/;

/** baseName is a path's last part. */
export const baseName = (path: string) => path.split("/").pop() ?? path;

/** isSet says somebody wrote the value in a file. */
export const isSet = (s: Setting) => !!s.origin?.set;

/** originWords says where a value comes from: the file and whose it is, or how f10 came to it. */
export function originWords(o: SettingOrigin | undefined): string {
  if (!o?.set) return o?.text ?? "";
  if (!o.file) return o.layer === "edition" ? "the edition" : o.text;
  const whose = o.layer === "user" ? "yours, for every project" : o.layer;
  return whose ? `${baseName(o.file)} (${whose})` : baseName(o.file);
}

export type Group = { name: string; rows: Setting[] };

/** groupsOf is the project's plain settings by subject, in the order the daemon lists them. */
export function groupsOf(s: Settings, onlySet: boolean): Group[] {
  const groups = new Map<string, Setting[]>();
  for (const row of s.project) {
    if (DRAWN.test(row.key) || (onlySet && !isSet(row))) continue;
    const name = row.group || "Other";
    groups.set(name, [...(groups.get(name) ?? []), row]);
  }
  return [...groups].map(([name, rows]) => ({ name, rows }));
}

/** ceilingOf is the cap on every pace. */
export const ceilingOf = (s: Settings) => s.project.filter((x) => x.key.startsWith("ceiling."));

/** named is one of the project's settings. */
export const named = (s: Settings, key: string) => s.project.find((x) => x.key === key);

/** problemsOf is every problem once: a file's own can also be among those that stop commands. */
export function problemsOf(s: Settings): SettingsProblem[] {
  const out: SettingsProblem[] = [];
  const same = (a: SettingsProblem) => (b: SettingsProblem) => a.message === b.message && baseName(a.file) === baseName(b.file);
  for (const p of [...s.problems, ...s.machine.flatMap((f) => f.problems)]) {
    if (!out.some(same(p))) out.push(p);
  }
  return out;
}

/** countLine says how many of the project's settings somebody set. */
export function countLine(s: Settings): string {
  const set = s.project.filter(isSet).length;
  return `${set} of ${s.project.length} settings are set in a file. The rest are defaults or detected.`;
}
