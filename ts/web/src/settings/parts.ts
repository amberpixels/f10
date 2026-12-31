import type { SettingEntry, SettingFlowStep, SettingPart, SettingMistake } from "../../../gen/f10/v1/projects_pb";

/** A StepPart is a flow's entry in parts. k tells two of the same step apart while they are moved. */
export type StepPart = { k: number; step: string; arg?: string; label?: string };

let last = 0;
/** keyed gives each entry a name of its own. */
export const keyed = (list: Omit<StepPart, "k">[]): StepPart[] => list.map((x) => ({ ...x, k: ++last }));

/** partsOf is an entry's value in parts. */
export function partsOf<T>(e: SettingEntry | undefined, none: T): T {
  if (!e?.partsJson) return none;
  return JSON.parse(e.partsJson) as T;
}

/** lastName is a setting's own name, without the map it is in. */
export const lastName = (e: SettingEntry, map: SettingEntry) => e.name.slice(map.name.length + 1);

/** stepOf is a step's words. One nobody describes goes by its name. */
export const stepOf = (steps: SettingFlowStep[], name: string) => steps.find((s) => s.name === name);
export const stepLabel = (steps: SettingFlowStep[], name: string) => stepOf(steps, name)?.label ?? name;

/** argWords is an entry's argument as a person reads it. */
export function argWords(steps: SettingFlowStep[], x: Pick<StepPart, "step" | "arg">): string {
  if (!x.arg) return "";
  const s = stepOf(steps, x.step);
  const words = (v: string) => s?.args.find((a) => a.value === v)?.label ?? v;
  return s?.several ? x.arg.split(",").map(words).join(", ") : words(x.arg);
}

/**
 * placeFor is where a new step goes: after the picked one, else at the end.
 * One that has a place of its own takes it, and none goes past the one that
 * stands last.
 */
export function placeFor(steps: SettingFlowStep[], list: StepPart[], name: string, picked: number): number {
  const stands = stepOf(steps, name)?.stands;
  if (stands === "first") return 0;
  if (stands === "last") return list.length;
  const ends = list.length > 0 && stepOf(steps, list[list.length - 1].step)?.stands === "last";
  return Math.min(picked < 0 ? list.length : picked + 1, ends ? list.length - 1 : list.length);
}

/** isOf says a mistake is about the setting, or about a key of it. */
export const isOf = (m: SettingMistake, name: string) => !!m.setting && (m.setting === name || m.setting.startsWith(`${name}.`));

/** A Profile is an agent in parts. */
export type Profile = { kind?: string; model?: string; effort?: string };
export type Models = Record<string, Profile>;

/** without is a value with one field out of it. */
export function without<T extends object>(v: T, key: string): T {
  const { [key as keyof T]: _, ...rest } = v;
  return rest as T;
}

/** setPart is a value with a part changed. An empty one is taken out, and with it each part that counted only beside the old value. */
export function setPart(parts: SettingPart[], v: Record<string, unknown>, name: string, to: string): Record<string, unknown> {
  let out = to ? { ...v, [name]: to } : without(v, name);
  for (const p of parts) if (p.needs === name && p.needsValue !== to) out = without(out, p.name);
  return out;
}
