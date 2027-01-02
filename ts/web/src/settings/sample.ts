import { clone, create, fromJson, type JsonValue } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";

import {
  type CheckSettingResponse, CheckSettingResponseSchema, type SettingMistake, SettingMistakeSchema, SettingsFlowSchema,
  type ChangeSettingResponse, ChangeSettingResponseSchema, type SettingEntry, SettingEntrySchema, SettingRefusedSchema, type Settings, SettingsSchema,
} from "../../../gen/f10/v1/projects_pb";
import { type Calls, idOf } from "./saving";
// a Go test writes it from the real schema (TestSettingsFixture in cli/internal/api)
import schema from "./testdata/settings.json";

/** fresh is the settings of a project where almost nothing is set. Every setting there exists is among them. */
export const fresh = (): Settings => fromJson(SettingsSchema, schema as unknown as JsonValue);

type Change = Parameters<Calls["change"]>[0];
const byDefault = { $typeName: "f10.v1.SettingOrigin" as const, text: "default", set: false, layer: "", file: "", builtIn: false };

const refused = (text: string, code: Code, detail?: Record<string, unknown>) =>
  new ConnectError(text, code, undefined, detail && [{ desc: SettingRefusedSchema, value: detail }]);

/**
 * SampleFiles is the settings files of a daemon in memory, for the stylebook
 * and the tests. It keeps a mark per file, asks what the schema asks, and
 * refuses what is no number.
 */
export class SampleFiles {
  private version = 0;
  /** What the next change asks first, besides what its value asks. */
  asks: string[] = [];
  readonly sent: Change[] = [];

  constructor(public settings: Settings = fresh()) {}

  read = async (): Promise<Settings> => clone(SettingsSchema, this.settings);

  entry = (id: string) => this.settings.entries.find((e) => idOf(e) === id)!;

  private mark = (file: string) => this.settings.marks.find((m) => m.file === file)!;

  /** put writes an entry as somebody's edit would: the value, whose it is and the file's mark. undefined takes it out. */
  put(id: string, value: string | undefined): SettingEntry {
    const e = this.entry(id);
    const before = e.fallback ?? { $typeName: "f10.v1.SettingFallback" as const, value: e.value, note: e.note, origin: e.origin };
    if (value === undefined) {
      Object.assign(e, { value: before.value, note: before.note, origin: before.origin ?? byDefault, fallback: undefined });
    } else {
      const layer = e.person ? "user" : "main";
      Object.assign(e, { value, note: "", fallback: before, origin: { ...byDefault, text: `declared (${layer})`, set: true, layer, file: e.writes } });
    }
    this.mark(e.writes).mark = `mark ${++this.version}`;
    return e;
  }

  /** The map a name is in, and the entry in it, for what the page changes in a form. */
  private formOf(c: { name: string; person: boolean }) {
    const [top, ...rest] = c.name.split(".");
    const map = this.settings.entries.find((e) => e.name === top && e.person === c.person && e.kind?.name === "map" && ["flow", "agent", "service"].includes(e.kind.each?.name ?? ""));
    return map && { map, key: rest.join("."), one: map.entries.find((e) => e.name === c.name) };
  }

  /** wrongIn is the few rules of the daemon the samples need. */
  private wrongIn(c: Tried): SettingMistake[] {
    const at = (text: string, step = 0, field = "", setting = c.name) => create(SettingMistakeSchema, { setting, step, field, text });
    if (c.unset || !c.value) return [];
    const v = JSON.parse(c.value);
    if (c.name.startsWith("flows.")) {
      const steps = v as { step: string; label?: string }[];
      if (!/^[a-z-]+$/.test(c.rename || c.name.slice(6))) return [at(`"${c.rename || c.name.slice(6)}" is not a lowercase name`, 0, "name")];
      return steps.flatMap((x, i) => [
        ...(x.step === "plan" && i > 0 ? [at("plan comes first, since ship runs only the entries after it", i + 1)] : []),
        ...(x.step === "finish" && i < steps.length - 1 ? [at("finish comes last, since the daemon runs it once ship is done", i + 1)] : []),
      ]);
    }
    if (c.name.startsWith("services.")) return [...(v.command ? [] : [at("command: is missing", 0, "command")]), ...(v.port === "task" && v.scope === "shared" ? [at("port: task needs a task, and a shared service has none: use free or a number", 0, "port")] : [])];
    return [];
  }

  /** What a form's change asks first. */
  formAsks: string[] = [];

  check = async (c: Tried): Promise<CheckSettingResponse> => create(CheckSettingResponseSchema, { mistakes: this.wrongIn(c), asks: this.wrongIn(c).length ? [] : this.formAsks });

  private putForm(c: Tried, { map, one }: { map: SettingEntry; one?: SettingEntry }) {
    this.mark(map.writes).mark = `mark ${++this.version}`;
    const layer = c.person ? "user" : "main";
    const set = { ...byDefault, text: `declared (${layer})`, set: true, layer, file: map.writes };
    const made = (name: string, parts: unknown, old?: SettingEntry) =>
      create(SettingEntrySchema, { ...(old ?? create(SettingEntrySchema)), name, label: map.label, person: map.person, kind: map.kind!.each, changeable: map.changeable, writes: map.writes, noControl: true, partsJson: JSON.stringify(parts), value: wordsOf(map.kind!.each!.name, parts), origin: set });
    if (map.kind!.each!.name === "agent" && c.name === map.name) {
      const others = map.entries.filter((e) => e.origin?.file !== map.writes);
      const own = Object.entries(c.unset ? {} : JSON.parse(c.value)).map(([k, v]) => made(`${map.name}.${k}`, v));
      map.entries = [...own, ...others.filter((e) => !own.some((o) => o.name === e.name))];
      return;
    }
    const name = c.rename ? `${map.name}.${c.rename}` : c.name;
    const next = c.unset ? undefined : made(name, c.value ? JSON.parse(c.value) : JSON.parse(one!.partsJson), one);
    map.entries = one ? map.entries.flatMap((e) => (e !== one ? [e] : next ? [next] : [])) : [...map.entries, next!];
    if (map.kind!.each!.name !== "flow") return;
    const short = (n: string) => n.slice(map.name.length + 1);
    this.settings.flows = map.entries.map((e) => {
      const had = this.settings.flows.find((f) => f.name === short(e.name) || (e === next && f.name === short(c.name)));
      return create(SettingsFlowSchema, { ...(had ?? { taken: ["A task takes it when it is named, with --flow " + short(e.name) + "."] }), name: short(e.name), steps: e.value.split(" ") });
    });
  }

  private changeForm(c: Tried & { mark: string; agreed: boolean }, form: { map: SettingEntry; one?: SettingEntry }): ChangeSettingResponse {
    const mark = this.mark(form.map.writes);
    const now = form.one ?? create(SettingEntrySchema, { name: c.name, person: c.person });
    if (c.mark !== mark.mark) throw refused("the file changed since it was read, so nothing was written", Code.Aborted, { now: clone(SettingEntrySchema, c.name === form.map.name ? form.map : now), mark: { ...mark } });
    const mistakes = this.wrongIn(c);
    if (mistakes.length) throw refused(mistakes.map((m) => m.text).join("; "), Code.InvalidArgument, { mistakes });
    if (this.formAsks.length && !c.agreed) throw refused(this.formAsks.join(" "), Code.FailedPrecondition, { asks: this.formAsks });
    this.putForm(c, form);
    return create(ChangeSettingResponseSchema, { mark: { ...mark }, written: true, entry: form.one && clone(SettingEntrySchema, form.one) });
  }

  /** byHand is somebody's edit of a form's setting in its file. */
  byHand(name: string, parts: unknown, person = false) {
    const c = { name, person, value: JSON.stringify(parts), unset: false, rename: "" };
    this.putForm(c, this.formOf(c)!);
  }

  change = async (c: Change): Promise<ChangeSettingResponse> => {
    this.sent.push(c);
    const form = this.formOf(c);
    if (form) return this.changeForm({ ...c, rename: c.rename ?? "" }, form);
    const id = `${c.person ? "person" : "project"} ${c.name}`;
    const e = this.entry(id);
    const mark = this.mark(e.writes);
    if (c.mark !== mark.mark) throw refused(`${e.writes} changed since it was read, so nothing was written`, Code.Aborted, { now: clone(SettingEntrySchema, e), mark: { ...mark } });
    if (!c.unset && !c.value) throw refused(`${c.name}: the value is empty; unset the setting to go back to its default`, Code.InvalidArgument);
    if (!c.unset && e.kind?.name === "number" && !/^\d+$/.test(c.value)) throw refused(`${c.name}: "${c.value}" is not a positive number`, Code.InvalidArgument);
    const becomes = c.unset ? (e.fallback?.value ?? e.value) : c.value;
    const asks = [...this.asks, ...(becomes !== e.value && e.asks[becomes] ? [e.asks[becomes]] : [])];
    if (asks.length && !c.agreed) throw refused(asks.join(" "), Code.FailedPrecondition, { asks });
    const wasSet = !!e.fallback;
    const old = wasSet ? e.value : "";
    if (c.unset ? !wasSet : old === c.value) return create(ChangeSettingResponseSchema, { entry: clone(SettingEntrySchema, e), mark: { ...mark }, old, wasSet, written: false });
    this.put(id, c.unset ? undefined : c.value);
    return create(ChangeSettingResponseSchema, { entry: clone(SettingEntrySchema, e), mark: { ...mark }, old, wasSet, written: true });
  };
}

type Tried = { name: string; person: boolean; value: string; unset: boolean; rename: string };

type Step = { step: string; arg?: string; label?: string };
/** wordsOf is a value in parts as its file has it. */
function wordsOf(kind: string, parts: unknown): string {
  if (kind === "flow") return (parts as Step[]).map((x) => `${x.step}${x.arg ? `:${x.arg}` : ""}${x.label ? `[${x.label}]` : ""}`).join(" ");
  if (kind === "agent") return Object.values(parts as object).join(":");
  return JSON.stringify(parts);
}

/** formed is a project with flows, models and servers of its own, for what draws their forms. */
export function formed(files: SampleFiles): SampleFiles {
  files.byHand("flows.default", [{ step: "plan" }, { step: "judge" }, { step: "implement" }, { step: "pr" }, { step: "review", arg: "local" }, { step: "judge" }, { step: "cleanup" }, { step: "pr", label: "polish" }, { step: "finish" }]);
  files.byHand("flows.prose", [{ step: "implement" }, { step: "cleanup", arg: "prose" }, { step: "pr" }]);
  files.byHand("agents", { default: { model: "opus", effort: "high" }, cleanup: { model: "haiku" } }, true);
  files.byHand("agents", { review: { model: "opus", effort: "max" } });
  files.byHand("services.web", { command: "bin/dev -p $PORT", port: "task", env: { RAILS_ENV: "development" } });
  files.byHand("services.worker", { command: "bin/worker", scope: "shared" });
  return files;
}

const ONLY_HERE = "settings are changed only on the computer f10 runs on";

/** onDevice is the settings as another device reads them. */
export function onDevice(s: Settings): Settings {
  const base = (path: string) => path.split("/").pop() ?? "";
  const cut = (e: SettingEntry): SettingEntry => {
    const withheld = ["list", "command"].includes(e.kind?.name ?? "");
    const origin = e.origin && { ...e.origin, file: base(e.origin.file) };
    return { ...e, entries: [], partsJson: "", steps: [], keys: [], changeable: false, whyNot: ONLY_HERE, writes: "", fallback: undefined, origin, withheld, ...(withheld && { value: "", note: "" }) };
  };
  return {
    ...s, whole: false, marks: [], entries: s.entries.map(cut), layers: s.layers.map((l) => ({ ...l, file: base(l.file) })),
    machine: s.machine.map((f) => ({ ...f, path: "" })),
  };
}
