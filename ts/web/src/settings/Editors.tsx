import type { ComponentChildren } from "preact";
import { useRef } from "preact/hooks";

import type { SettingEntry, SettingMistake, Settings } from "../../../gen/f10/v1/projects_pb";
import { Button, Field, Notice } from "../kit";
import { type Draft, type Forms, ownRows, type Subject, textOf } from "./draft";
import { FlowEditor, Wrong } from "./FlowEditor";
import { FlowSteps } from "./FlowSteps";
import { originWords, writtenOf } from "./model";
import { type ModelRow, ModelTable } from "./ModelTable";
import { isOf, keyed, lastName, type Models, partsOf, type Profile, type StepPart, without } from "./parts";
import { PartsForm } from "./PartsForm";
import { idOf } from "./saving";
import "./settings.css";
import { Sure } from "./Sure";
import { Value, ValueRows } from "./ValueRows";

type P = { s: Settings; e: SettingEntry; forms: Forms };

/** What kind of editor a map has, by what each of its keys holds. */
const EDITORS: Record<string, (p: P) => ComponentChildren> = { flow: Flows, agent: ModelsOf, service: Servers };

/** Editor is a setting of several parts in its form (hasEditor). */
export function Editor(p: P) {
  const Body = EDITORS[p.e.kind?.each?.name ?? ""];
  return (
    <div class="f-setforms" data-editor={idOf(p.e)}>
      {Body && <Body {...p} />}
    </div>
  );
}

const NEW = "+";
const idIn = (e: SettingEntry, name: string) => `${e.person ? "person" : "project"} ${e.name}.${name}`;

const subjectOf = (map: SettingEntry, one: SettingEntry | undefined, name: string, label: string): Subject => ({
  id: idIn(map, name), name: one?.name ?? "", under: map.name, person: map.person, file: map.writes, label, was: textOf(one),
});

/** gone is the drafts of settings that somebody took out of the file meanwhile. They are shown until the person has said what to do. */
const gone = <V,>(forms: Forms, e: SettingEntry) => [...forms.drafts.value.values()].filter((d) => d.under === e.name && d.person === e.person && d.name && !e.entries.some((x) => x.name === d.name)) as Draft<V>[];

/** aboutOf is a mistake with the setting it is of, where that is not the form's own. */
const aboutOf = (m: SettingMistake, name: string) => (m.setting && !isOf(m, name) ? `${m.setting}: ${m.text}` : m.text);

/** The edition's own cannot be changed from here: the project's would have to take its whole place. */
const fixed = (e: SettingEntry) => !e.changeable || e.origin?.layer === "edition";

const HEAD = "[data-formhead]";
/** onward hands the focus on from a key that went with its press. */
const onward = (root: HTMLElement | null, sel = HEAD) => requestAnimationFrame(() => root?.querySelector<HTMLElement>(sel)?.focus());

/**
 * Form is one setting with what is changed in it: its name, its editor, what
 * is wrong with it as a whole, and Save. here says which mistakes the editor
 * shows itself.
 */
function Form<V>(p: {
  forms: Forms;
  subject: Subject;
  now?: SettingEntry;
  title: string;
  about?: ComponentChildren;
  draft?: Draft<V>;
  here: (m: SettingMistake) => boolean;
  /** Names that are taken. */
  taken?: string[];
  /** The name can be changed, or has to be given. */
  named?: { value: string; can: boolean };
  nameLabel?: string;
  onName?: (name: string | undefined) => void;
  /** What taking it out does, where it can be. */
  removing?: { key: string; words: string };
  onGone?: () => void;
  note?: string;
  children: ComponentChildren;
}) {
  const { forms, subject, draft, now } = p;
  const root = useRef<HTMLElement>(null);
  const id = subject.id;
  const wrong = draft?.mistakes ?? [];
  const inName = wrong.filter((m) => m.field === "name" && (!m.setting || isOf(m, subject.name) || !subject.name));
  // two servers that clash are both told of, and one line is enough here
  const shown = new Set(wrong.filter(p.here).map((m) => m.text));
  const over = [...wrong.filter((m) => !p.here(m) && !inName.includes(m) && !shown.has(m.text)).map((m) => aboutOf(m, subject.name)), ...(draft?.failed ? [draft.failed] : [])];
  const conflict = !!draft && forms.conflict(draft, now);
  const going = forms.going.value.get(id);
  const notes = forms.notes.value.get(id) ?? [];
  const isNew = !subject.name;

  // under its new name it is another form
  const done = () => {
    const to = draft?.called?.trim();
    if (to) onward(document.body, `[data-form="${subject.person ? "person" : "project"} ${subject.under}.${to}"] ${HEAD}`);
    else onward(root.current);
  };
  const save = async () => {
    // the first thing that is wrong, in the order the page shows them
    const first = () => root.current?.querySelector<HTMLElement>('.step.bad, [aria-invalid="true"], tr:has(.f-wrong) button, [data-part]:has(.f-bad) :is(button, input), .f-over');
    if (await forms.save(id, p.taken)) return done();
    const left = forms.draft(id);
    if (left?.mistakes.length || left?.failed) requestAnimationFrame(() => first()?.focus());
  };
  const after = (ok: boolean) => (ok ? done() : requestAnimationFrame(() => root.current?.querySelector<HTMLElement>(".f-over")?.focus()));
  return (
    <section ref={root} class="f-setform" data-form={id} aria-label={p.title} aria-busy={draft?.busy || undefined}>
      <header>
        <div>
          <h3 tabIndex={-1} data-formhead>
            {p.title}
          </h3>
          {p.about && <p class="f-muted">{p.about}</p>}
        </div>
        {!isNew && (
          <div class="keys">
            {p.named?.can && draft?.called === undefined && (
              <Button kind="quiet" onClick={() => (p.onName?.(p.named!.value), onward(root.current, "[data-name] input"))}>
                Rename
              </Button>
            )}
            {p.removing && (
              <Button kind="quiet" busy={going?.busy && !going.words.length} onClick={() => void forms.remove(subject)}>
                {p.removing.key}
              </Button>
            )}
          </div>
        )}
      </header>
      {going && !going.busy && going.mistakes.length > 0 && (
        <Notice tone="bad">
          {going.mistakes.map((m) => aboutOf(m, subject.name)).join(" ")}
          <Button kind="quiet" onClick={() => (forms.stay(id), onward(root.current))}>
            Close
          </Button>
        </Notice>
      )}
      {going && !going.busy && going.mistakes.length === 0 && p.removing && (
        <Sure
          key={going.words.join()}
          words={[p.removing.words, ...going.words]}
          no="Keep it"
          yes={`Yes, ${p.removing.key.toLowerCase()} it`}
          onNo={() => (forms.stay(id), onward(root.current))}
          onYes={async () => (await forms.removeNow(id)) && p.onGone?.()}
        />
      )}
      {draft?.called !== undefined && (
        <div data-name>
          <Field label={p.nameLabel ?? "Name"} hint="A short word in lower case" error={inName.map((m) => m.text).join(" ") || undefined} value={draft.called} onInput={(v) => p.onName?.(v)} />
        </div>
      )}
      {p.children}
      {notes.map((n) => (
        <p key={n} class="f-muted f-small">
          {n[0].toUpperCase() + n.slice(1)}
        </p>
      ))}
      {over.length > 0 && (
        <div class="f-over" tabIndex={-1} role="group" aria-label="What is wrong">
          <Wrong texts={[...new Set(over)]} />
        </div>
      )}
      {draft?.ask ? (
        <Sure words={draft.ask.words} yes="Yes, save it" onYes={async () => after(await forms.yes(id))} onNo={() => (forms.no(id), onward(root.current))} />
      ) : (
        draft && (
          <div class="foot">
            {conflict ? (
              <>
                <p>{now ? "It changed in the file since you began." : "It was taken out of the file since you began."}</p>
                <Button onClick={() => forms.keepMine(id, now)}>Save mine</Button>
                <Button onClick={() => (forms.drop(id), now ? onward(root.current) : p.onGone?.())}>Use the file's</Button>
              </>
            ) : (
              <>
                <Button kind="primary" busy={draft.busy} busyLabel="Saving" onClick={() => void save()}>
                  Save
                </Button>
                <Button onClick={() => (forms.drop(id), isNew ? p.onGone?.() : onward(root.current))}>{isNew ? "Leave it" : "Put it back"}</Button>
                <span class="f-muted">{draft.asks.length ? draft.asks.join(" ") : (p.note ?? "Nothing uses this before you save it.")}</span>
              </>
            )}
          </div>
        )
      )}
    </section>
  );
}

/** Adding is the key that opens an empty form, and the notes of what was taken out last. */
function Adding({ e, forms, words, onAdd }: { e: SettingEntry; forms: Forms; words: string; onAdd: () => void }) {
  return (
    <div class="f-adding">
      {(forms.notes.value.get(e.name) ?? []).map((n) => (
        <p key={n} class="f-muted f-small">
          {n[0].toUpperCase() + n.slice(1)}
        </p>
      ))}
      {!fixed(e) && !forms.draft(idIn(e, NEW)) && (
        <Button icon="plus" data-add={e.name} onClick={onAdd}>
          {words}
        </Button>
      )}
    </div>
  );
}

/** stepsWrong is what is wrong with each step of one flow, by its place. */
function stepsWrong(list: SettingMistake[], name: string): Map<number, string[]> {
  const out = new Map<number, string[]>();
  for (const m of list) if (m.step && m.setting === name) out.set(m.step - 1, [...(out.get(m.step - 1) ?? []), m.text]);
  return out;
}

type Wire = Omit<StepPart, "k">;

/** The keys of the steps a flow began with, kept while its text is the same. */
const begun = new Map<string, { text: string; steps: StepPart[] }>();
function stepsOf(id: string, e: SettingEntry): StepPart[] {
  const had = begun.get(id);
  if (had?.text === e.partsJson) return had.steps;
  const steps = keyed(partsOf<Wire[]>(e, []));
  begun.set(id, { text: e.partsJson, steps });
  return steps;
}

function Flows({ s, e, forms }: P) {
  const root = useRef<HTMLDivElement>(null);
  if (!s.whole) {
    const flows = s.project.find((x) => x.key === e.name);
    return (
      <>
        {flows?.withheld && <Value s={flows} />}
        {s.flows.map((f) => (
          <FlowSteps key={f.name} flow={f} />
        ))}
      </>
    );
  }
  const names = s.flows.map((f) => f.name);
  const list = e.entries.map((x) => ({ name: lastName(x, e), x })).sort((a, b) => names.indexOf(a.name) - names.indexOf(b.name));
  const card = (name: string, x: SettingEntry | undefined) => {
    const id = idIn(e, name);
    const d = forms.draft<StepPart[]>(id);
    const told = s.flows.find((f) => f.name === name);
    const from = x && stepsOf(id, x);
    const steps = d?.value ?? from ?? [];
    const setting = x?.name || d?.name || (d?.called?.trim() ? `${e.name}.${d.called.trim()}` : "");
    const isNew = !x && !d?.name;
    const title = isNew ? "A new flow" : name;
    const subject = x || !d?.name ? subjectOf(e, x, name, x ? `The ${name} flow` : "The new flow") : d;
    const off = x ? fixed(x) : false;
    const edit = (change: { value?: StepPart[]; called?: string }) => forms.edit(subject, from, change);
    return (
      <Form<StepPart[]>
        key={id}
        forms={forms}
        subject={subject}
        now={x}
        title={title}
        about={x ? [...(told?.taken ?? []), ...(x.origin?.layer === "edition" ? ["The edition sets it."] : [])].join(" ") : isNew && "It starts as a copy of the one every task takes."}
        draft={d}
        here={(m) => m.step > 0 && m.setting === setting}
        taken={names}
        named={{ value: name, can: !off && !told?.keepsName && !!x?.origin?.set }}
        onName={(called) => edit({ called })}
        removing={
          x?.origin?.set && !off
            ? told?.always
              ? { key: "Reset", words: "The built-in steps come back." }
              : { key: "Remove", words: `This takes the ${name} flow out of the file.` }
            : undefined
        }
        onGone={() => onward(root.current, `[data-add="${e.name}"]`)}
      >
        <FlowEditor name={title} steps={steps} known={e.steps} wrong={stepsWrong(d?.mistakes ?? [], setting)} disabled={off} onChange={(value) => edit({ value })} />
      </Form>
    );
  };
  const start = () => {
    const usual = s.flows.find((f) => f.always)?.name;
    const copy = keyed(partsOf<Wire[]>(list.find((x) => x.name === usual)?.x, []));
    forms.edit<StepPart[]>(subjectOf(e, undefined, NEW, "The new flow"), undefined, { value: copy, called: "" });
    onward(root.current, `[data-form="${idIn(e, NEW)}"] [data-name] input`);
  };
  return (
    <div ref={root} class="f-setforms">
      <p class="f-muted">A task that is being built keeps the steps it began with.</p>
      {list.map(({ name, x }) => card(name, x))}
      {gone<StepPart[]>(forms, e).map((d) => card(d.name.slice(e.name.length + 1), undefined))}
      {forms.draft(idIn(e, NEW)) && card(NEW, undefined)}
      <Adding e={e} forms={forms} words="Add a flow" onAdd={start} />
    </div>
  );
}

const rowsIn = (e: SettingEntry | undefined, list: SettingEntry[]): Models => Object.fromEntries(list.map((x) => [lastName(x, e!), partsOf<Profile>(x, {})]));

function ModelsOf({ s, e, forms }: P) {
  if (!s.whole) return <ValueRows rows={writtenOf(s, e)} />;
  const id = `${e.person ? "person" : "project"} ${e.name}`;
  const d = forms.draft<Models>(id);
  const from = rowsIn(e, ownRows(e));
  const own = d?.value ?? from;
  const mine = e.person ? undefined : s.entries.find((x) => x.person && x.name === e.name);
  const yours = mine ? rowsIn(mine, ownRows(mine)) : {};
  const baked = rowsIn(e, e.entries.filter((x) => x.origin?.layer === "edition"));
  const under = (key: string): ModelRow["under"] => (baked[key] ? { value: baked[key], whose: "The edition's" } : yours[key] ? { value: yours[key], whose: "Your default" } : undefined);
  const wrongAt = (key: string) => (d?.mistakes ?? []).filter((m) => m.setting === `${e.name}.${key}`).map((m) => m.text);
  const rows: ModelRow[] = e.keys.map((k, i) => ({ key: k.value, label: k.label, about: k.line, own: own[k.value], under: under(k.value), first: i === 0, wrong: wrongAt(k.value) }));
  const subject: Subject = { id, name: e.name, under: "", person: e.person, file: e.writes, label: e.label, was: textOf(e) };
  return (
    <Form<Models>
      forms={forms}
      subject={subject}
      now={e}
      title={e.label}
      about={e.person ? "What each step runs on in every project that says nothing else." : "What each step runs on here. A model says how able the agent is, and the effort how long it thinks."}
      draft={d}
      here={(m) => rows.some((r) => m.setting === `${e.name}.${r.key}`)}
    >
      <ModelTable
        label={e.person ? "Your models" : "The project's models"}
        parts={e.kind?.each?.parts ?? []}
        rows={rows}
        disabled={fixed(e)}
        onChange={(key, row) => forms.edit(subject, from, { value: row ? { ...own, [key]: row } : without(own, key) })}
      />
    </Form>
  );
}

type Service = Record<string, unknown>;

function Servers({ s, e, forms }: P) {
  const root = useRef<HTMLDivElement>(null);
  if (!s.whole) return <ValueRows rows={writtenOf(s, e)} />;
  const names = e.entries.map((x) => lastName(x, e));
  const parts = e.kind?.each?.parts ?? [];
  const card = (name: string, x: SettingEntry | undefined) => {
    const id = idIn(e, name);
    const d = forms.draft<Service>(id);
    const from = x && partsOf<Service>(x, {});
    const value = d?.value ?? from ?? {};
    const setting = x?.name || d?.name || (d?.called?.trim() ? `${e.name}.${d.called.trim()}` : "");
    const wrong = new Map<string, string[]>();
    for (const m of d?.mistakes ?? []) if (m.setting === setting && m.field) wrong.set(m.field, [...(wrong.get(m.field) ?? []), m.text]);
    const shown = (m: SettingMistake) => m.setting === setting && parts.some((p) => p.name === m.field && !p.noControl && (!p.needs || value[p.needs] === p.needsValue));
    const isNew = !x && !d?.name;
    const subject = x || !d?.name ? subjectOf(e, x, name, x ? `The server ${name}` : "The new server") : d;
    const off = x ? fixed(x) : false;
    const edit = (change: { value?: Service; called?: string }) => forms.edit(subject, from, change);
    return (
      <Form<Service>
        key={id}
        forms={forms}
        subject={subject}
        now={x}
        title={isNew ? "A new server" : name}
        about={x?.origin?.set && x.origin.file !== x.writes ? `From ${originWords(x.origin)}.` : undefined}
        draft={d}
        here={shown}
        taken={names}
        onName={(called) => edit({ called })}
        removing={x && !off ? { key: "Remove", words: `This takes ${name} out of the file. One that runs goes on until it is stopped.` } : undefined}
        onGone={() => onward(root.current, `[data-add="${e.name}"]`)}
      >
        <PartsForm key={x?.partsJson} parts={parts} value={value} wrong={wrong} disabled={off} onChange={(v) => edit({ value: v })} />
      </Form>
    );
  };
  return (
    <div ref={root} class="f-setforms">
      <p class="f-muted">A server that runs takes a change when it is started again. One keeps its name, because its runs are kept under it.</p>
      {e.entries.map((x) => card(lastName(x, e), x))}
      {gone<Service>(forms, e).map((d) => card(d.name.slice(e.name.length + 1), undefined))}
      {forms.draft(idIn(e, NEW)) && card(NEW, undefined)}
      <Adding
        e={e}
        forms={forms}
        words="Add a server"
        onAdd={() => {
          forms.edit<Service>(subjectOf(e, undefined, NEW, "The new server"), undefined, { value: {}, called: "" });
          onward(root.current, `[data-form="${idIn(e, NEW)}"] [data-name] input`);
        }}
      />
    </div>
  );
}
