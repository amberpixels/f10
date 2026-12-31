import { clone, create, fromJson, type JsonValue } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";

import {
  type ChangeSettingResponse, ChangeSettingResponseSchema, type SettingEntry, SettingEntrySchema, SettingRefusedSchema, type Settings, SettingsSchema,
} from "../../../gen/f10/v1/projects_pb";
import { type Calls, idOf } from "./saving";
// a Go test writes it from the real schema (TestSettingsFixture in cli/internal/api)
import schema from "./testdata/settings.json";

/** fresh is the settings of a project where almost nothing is set. Every setting there exists is among them. */
export const fresh = (): Settings => fromJson(SettingsSchema, schema as unknown as JsonValue);

type Change = Parameters<Calls["change"]>[0];
const byDefault = { $typeName: "f10.v1.SettingOrigin" as const, text: "default", set: false, layer: "", file: "" };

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

  change = async (c: Change): Promise<ChangeSettingResponse> => {
    this.sent.push(c);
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

const ONLY_HERE = "settings are changed only on the computer f10 runs on";

/** onDevice is the settings as another device reads them. */
export function onDevice(s: Settings): Settings {
  const base = (path: string) => path.split("/").pop() ?? "";
  const cut = (e: SettingEntry): SettingEntry => {
    const withheld = ["list", "command"].includes(e.kind?.name ?? "");
    const origin = e.origin && { ...e.origin, file: base(e.origin.file) };
    return { ...e, changeable: false, whyNot: ONLY_HERE, writes: "", fallback: undefined, origin, withheld, ...(withheld && { value: "", note: "" }) };
  };
  return {
    ...s, whole: false, marks: [], entries: s.entries.map(cut), layers: s.layers.map((l) => ({ ...l, file: base(l.file) })),
    machine: s.machine.map((f) => ({ ...f, path: "" })),
  };
}
