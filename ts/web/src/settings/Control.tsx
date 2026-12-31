import type { SettingEntry, Settings } from "../../../gen/f10/v1/projects_pb";
import { Button, Choices, Field, OptionGroup, Segmented, Select, Switch } from "../kit";
import { backTo, listOf, mayReset, optionsOf, pacesFor } from "./model";
import { conflictOf, idOf, type Saving } from "./saving";
import { SettingRow } from "./SettingRow";
import { ELSEWHERE } from "./ValueRows";

type Drawn = { s: Settings; e: SettingEntry; saving: Saving; disabled: boolean; describedBy?: string };

/** Up to this many choices stand beside each other. */
const FEW = 4;

/** The speed is the one setting known by its name: its values are the project's own paces, which no kind lists. */
const isSpeed = (e: SettingEntry) => e.name === "pace";
const linesOf = (e: SettingEntry) => e.kind?.name === "choice" && e.words.some((w) => w.line);
/** Days beside a word that stands for all of them. */
const isDays = (e: SettingEntry) => e.kind?.name === "choices" && ["on", "off"].every((w) => e.kind!.alone.includes(w));

/** Days is a switch, and the days under it while it is on. They are the person's own until one is picked here. */
function Days({ s, e, saving, disabled, describedBy }: Drawn) {
  const id = idOf(e);
  const mine = s.entries.find((x) => x.person && x.name === e.name);
  const days = (value: string) => listOf(value === "on" ? (mine?.value ?? "") : value);
  const order = optionsOf(e).map((o) => o.value);
  const pick = (day: string, on: boolean) => {
    // the last one asked for counts, so two quick picks are both in
    const now = days(saving.row(id).wanted ?? e.value);
    const next = order.filter((d) => (d === day ? on : now.includes(d)));
    saving.change(id, { value: next.join(", ") || "[]" });
  };
  return (
    <>
      <Switch label={e.label} on={!!e.value && e.value !== "off"} disabled={disabled} describedBy={describedBy} onChange={(on) => saving.change(id, { value: on ? "on" : "off" })} />
      {e.value && e.value !== "off" && <Choices label={`${e.label}, which`} options={optionsOf(e)} value={days(e.value)} disabled={disabled} onChange={pick} />}
      {e.value === "on" && <span class="f-muted f-small">Your default</span>}
    </>
  );
}

function Several({ e, saving, disabled, describedBy }: Drawn) {
  const id = idOf(e);
  const order = optionsOf(e);
  const pick = (value: string, on: boolean) => {
    const now = listOf(saving.row(id).wanted ?? e.value);
    const next = order.map((o) => o.value).filter((v) => (v === value ? on : now.includes(v)));
    saving.change(id, { value: next.join(", ") || "[]" });
  };
  return <Choices label={e.label} options={order} value={listOf(e.value)} disabled={disabled} describedBy={describedBy} onChange={pick} />;
}

const TYPES: Record<string, Partial<Parameters<typeof Field>[0]>> = {
  time: { type: "time" },
  // a number box says nothing of what it cannot read
  number: { inputMode: "numeric" },
  command: { mono: true, multiline: true, grow: true, rows: 1 },
};

function hintOf(e: SettingEntry): string {
  const { name = "", example = "", choices = [] } = e.kind ?? {};
  const like = name === "time" || name === "number" || !example ? "" : `Such as ${[example, ...choices].join(", or ")}`;
  const empty = e.value || !e.note ? "" : `Now: ${e.note}`;
  return [empty, like, name === "list" ? "Commas between them" : ""].filter(Boolean).join(". ");
}

/** Typed is every value that is written out. The text is held by the page until it is in the file. */
function Typed({ e, saving, disabled, describedBy }: Drawn) {
  const id = idOf(e);
  const row = saving.row(id);
  return (
    <Field
      label={e.label}
      hideLabel
      {...TYPES[e.kind?.name ?? ""]}
      value={row.draft ?? e.value}
      hint={hintOf(e)}
      disabled={disabled}
      describedBy={describedBy}
      invalid={!!row.error}
      onInput={(text) => saving.type(id, text)}
      onCommit={() => saving.commit(id)}
      onAbandon={() => saving.useFile(id)}
    />
  );
}

/** Control is an entry's control, by its kind. A kind the page does not know is written out. */
function Control(p: Drawn) {
  const { s, e, saving, disabled, describedBy } = p;
  // against the last one asked for, so a quick way back counts too
  const pick = (value: string) => value !== (saving.row(idOf(e)).wanted ?? e.value) && saving.change(idOf(e), { value });
  const same = { label: e.label, value: e.value, disabled, describedBy, onChange: pick };
  if (isSpeed(e) || linesOf(e)) {
    return <OptionGroup {...same} legend={<span class="f-sr">{e.label}</span>} still options={isSpeed(e) ? pacesFor(s, e) : optionsOf(e)} />;
  }
  if (isDays(e)) return <Days {...p} />;
  switch (e.kind?.name) {
    case "switch":
      return <Switch label={e.label} on={e.value === "on"} disabled={disabled} describedBy={describedBy} onChange={(on) => pick(on ? "on" : "off")} />;
    case "choice":
      return e.kind.choices.length > FEW ? <Select {...same} hideLabel options={optionsOf(e)} hint={!e.value && e.note ? `Now: ${e.note}` : undefined} /> : <Segmented {...same} options={optionsOf(e)} />;
    case "choices":
      return <Several {...p} />;
    default:
      return <Typed {...p} />;
  }
}

/** EntryRow is one setting with its control and how it stands. why is why it cannot be changed, where the page has not said so already. */
export function EntryRow({ s, e, saving }: { s: Settings; e: SettingEntry; saving: Saving }) {
  const id = idOf(e);
  const row = saving.row(id);
  const { ask, saved } = row;
  const conflict = saving.conflict(id);
  const disabled = !e.changeable || !!e.idle;
  const notes = [...row.notes];
  if (e.kind?.name === "choice" && e.kind.choices.length <= FEW && !e.value && e.note) notes.push(`Now: ${e.note}`);
  // another file can win over the one a change goes to
  if (e.origin?.set && !e.person && e.origin.layer === "edition") notes.push("The edition sets it.");
  return (
    <SettingRow
      data-setting={id}
      label={e.label}
      about={`${e.about}.`}
      busy={row.busy > 0}
      stack={isSpeed(e) || linesOf(e) || e.kind?.name === "command"}
      idle={e.idle}
      error={conflict ? conflictOf(e) : row.error}
      notes={notes}
      fix={
        conflict ? (
          <>
            <Button onClick={() => saving.keepMine(id)}>Save mine</Button>
            <Button onClick={() => saving.useFile(id)}>Use the file's</Button>
          </>
        ) : (
          row.again && <Button onClick={() => saving.change(id, row.again!)}>Try again</Button>
        )
      }
      onUndo={saved && (() => saving.undo(id))}
      reset={e.changeable && mayReset(e) ? { to: backTo(e, e.fallback!), onReset: () => saving.change(id, { unset: true }) } : undefined}
      yours={!e.person && e.origin?.layer === "user"}
      ask={ask && { words: ask.words, onYes: () => saving.yes(id), onNo: () => saving.no(id) }}
    >
      {(describedBy) => (e.withheld ? <span class="f-muted">{ELSEWHERE}</span> : <Control s={s} e={e} saving={saving} disabled={disabled} describedBy={describedBy} />)}
    </SettingRow>
  );
}
