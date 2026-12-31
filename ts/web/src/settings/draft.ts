import { signal } from "@preact/signals";

import type { CheckSettingResponse, SettingEntry, SettingMistake } from "../../../gen/f10/v1/projects_pb";
import { message } from "../api";
import { type Outcome, type Saving, sayOf } from "./saving";

/** What a form changes: one setting of several parts, in one file. */
export type Subject = {
  /** The form's own name, which stays while the setting gets another. */
  id: string;
  /** The setting as the daemon names it, "" for one that is not there yet. */
  name: string;
  /** What its name starts with, such as flows, and "" for a whole map. */
  under: string;
  person: boolean;
  file: string;
  /** What to call it when something is said of it. */
  label: string;
  /** What the file says of it, to tell an edit by hand from none. */
  was: string;
};

/** A Draft is a form that was changed and not saved. */
export type Draft<V> = Subject & {
  value: V;
  /** The value as the form began, undefined for a new setting. */
  from?: V;
  /** The new name of the setting, where it is given one. */
  called?: string;
  busy: boolean;
  /** What the last try of this very value found. */
  mistakes: SettingMistake[];
  asks: string[];
  /** Why Save did not go through, where the value may be right. */
  failed?: string;
  /** The question Save met, and the file's mark it was asked at. */
  ask?: { words: string[]; mark: string };
};

/** What taking a setting out would meet. */
export type Going = { subject: Subject; mistakes: SettingMistake[]; words: string[]; mark: string; busy: boolean };

export type Check = (req: { name: string; person: boolean; value: string; unset: boolean; rename: string }) => Promise<CheckSettingResponse>;

/** sorted is a value whose text does not tell the order its keys were set in. */
const sorted = (_: string, v: unknown) => (v && typeof v === "object" && !Array.isArray(v) ? Object.fromEntries(Object.entries(v).sort(([a], [b]) => (a < b ? -1 : 1))) : v);
const same = (a: unknown, b: unknown) => JSON.stringify(a, sorted) === JSON.stringify(b, sorted);
/** k is the page's own mark of a step. */
const sent = (key: string, v: unknown) => (key === "k" ? undefined : v);

/** ownRows is the keys of a map that its file sets itself. */
export const ownRows = (e: SettingEntry | undefined) => (e?.entries ?? []).filter((x) => x.origin?.set && x.origin.file === x.writes);

/** textOf is what a file says of an entry. The text of a map is not its value, so its keys tell. */
export const textOf = (e: SettingEntry | undefined): string => {
  if (!e) return "";
  return e.kind?.name === "map" ? JSON.stringify(ownRows(e).map((x) => [x.name, x.value])) : e.value;
};

const plain = (text: string): SettingMistake => ({ $typeName: "f10.v1.SettingMistake", setting: "", step: 0, field: "", text });

/** How long typing rests before the value is tried. */
const REST = 150;

/**
 * Forms holds what is changed in the forms of the page and in no file yet.
 * Half a flow must not run, so nothing is sent before Save. Each change is
 * tried, and the daemon says what is wrong with it and where.
 */
export class Forms {
  readonly drafts = signal<ReadonlyMap<string, Draft<unknown>>>(new Map());
  readonly going = signal<ReadonlyMap<string, Going>>(new Map());
  /** What the daemon noted at the last save of a form. */
  readonly notes = signal<ReadonlyMap<string, string[]>>(new Map());
  private readonly tries = new Map<string, number>();

  constructor(private readonly saving: Saving, private readonly check: Check, private readonly rest = REST) {
    // what is wrong with one form can be settled in another one, or by hand
    saving.settings.subscribe(() => {
      for (const [id, d] of this.drafts.peek()) if (!d.busy) this.tryIt(id);
    });
  }

  draft = <V>(id: string) => this.drafts.value.get(id) as Draft<V> | undefined;

  private put(id: string, change: Partial<Draft<unknown>> | null) {
    const next = new Map(this.drafts.peek());
    const now = next.get(id);
    if (!change) next.delete(id);
    else if (now) next.set(id, { ...now, ...change });
    this.drafts.value = next;
  }

  private note(id: string, notes: string[]) {
    this.notes.value = new Map(this.notes.peek()).set(id, notes);
  }

  /** edit takes the form's new value. One that is as it began is no change. */
  edit<V>(subject: Subject, from: V | undefined, change: { value?: V; called?: string }) {
    const { id } = subject;
    const now = this.draft<V>(id) ?? { ...subject, from, value: (change.value ?? from) as V, busy: false, mistakes: [], asks: [] };
    const next = { ...now, ...change, ask: undefined, failed: undefined };
    if (this.notes.peek().get(id)?.length) this.note(id, []);
    if (next.from !== undefined && same(next.value, next.from) && next.called === undefined) return this.drop(id);
    this.drafts.value = new Map(this.drafts.peek()).set(id, next);
    this.tryIt(id);
  }

  drop(id: string) {
    this.tries.set(id, (this.tries.get(id) ?? 0) + 1);
    this.put(id, null);
  }

  /** request is the draft as a change. */
  private request(d: Draft<unknown>) {
    // a map with nothing in it is taken out of the file
    const value = !d.under && same(d.value, {}) ? "" : JSON.stringify(d.value, sent);
    const name = d.name || `${d.under}.${(d.called ?? "").trim()}`;
    const rename = d.name && d.called !== undefined && `${d.under}.${d.called.trim()}` !== d.name ? d.called.trim() : "";
    return { name, person: d.person, value, unset: value === "", rename };
  }

  private tryIt(id: string) {
    const mine = (this.tries.get(id) ?? 0) + 1;
    this.tries.set(id, mine);
    setTimeout(async () => {
      const d = this.drafts.peek().get(id);
      // one with no name yet has nothing to be tried as
      if (!d || this.tries.get(id) !== mine || (!d.name && !d.called?.trim())) return;
      let found: { mistakes: SettingMistake[]; asks: string[] };
      try {
        found = await this.check(this.request(d));
      } catch {
        return; // Save says it, should it fail there too
      }
      // only the newest answer is of the value that is shown
      if (this.tries.get(id) === mine) this.put(id, { mistakes: found.mistakes, asks: found.asks });
    }, this.rest);
  }

  /** conflict says the file has another value now than the form began with. */
  conflict(d: Draft<unknown>, now: SettingEntry | undefined): boolean {
    return !!d.name && !d.busy && textOf(now) !== d.was;
  }

  /** keepMine goes on with the draft over what the file has now. */
  keepMine(id: string, now: SettingEntry | undefined) {
    this.put(id, { was: textOf(now) });
    void this.save(id);
  }

  /** unsaved says something is changed and in no file. */
  unsaved = (): boolean => this.drafts.value.size > 0;

  /** save sends the whole value, and is true once it is in the file. taken are the names other settings have. */
  async save(id: string, taken: string[] = [], agreed?: string): Promise<boolean> {
    const d = this.drafts.peek().get(id);
    if (!d || d.busy) return false;
    const called = d.called?.trim();
    if (called !== undefined && (!called || (!d.name && taken.includes(called)))) {
      const text = called ? `There is a ${called} already.` : "Give it a name.";
      this.put(id, { mistakes: [{ ...plain(text), setting: d.name, field: "name" }] });
      return false;
    }
    const mine = (this.tries.get(id) ?? 0) + 1;
    this.tries.set(id, mine);
    this.put(id, { busy: true, ask: undefined, failed: undefined });
    // the mistakes can be those of what was typed a moment ago, so it is tried anew
    if (d.mistakes.length && agreed === undefined) {
      const found = await this.check(this.request(d)).catch(() => undefined);
      if (found?.mistakes.length) {
        this.put(id, this.tries.get(id) === mine ? { busy: false, mistakes: found.mistakes, asks: [] } : { busy: false });
        return false;
      }
    }
    const out = await this.saving.submit({ ...this.request(d), file: d.file, was: d.was, text: textOf, agreed });
    // it can be changed again while it is on its way
    const again = this.tries.get(id) !== mine;
    return this.took(d, out, again);
  }

  private took(d: Draft<unknown>, out: Outcome, again: boolean): boolean {
    const { id, label } = d;
    // under its new name it is another form, and what is noted shows there
    const then = d.called === undefined ? id : `${d.person ? "person" : "project"} ${d.under}.${d.called.trim()}`;
    switch (out.is) {
      case "done":
        this.put(id, again ? { busy: false, was: textOf(out.entry) } : null);
        this.note(then, out.notes);
        this.saving.said.value = sayOf(label, "Saved");
        return true;
      case "asks":
        this.put(id, { busy: false, ask: again ? undefined : { words: out.words, mark: out.mark } });
        return false;
      case "stale":
        this.put(id, { busy: false });
        this.saving.said.value = sayOf(label, "It changed in the file meanwhile, so nothing was saved.");
        return false;
      case "refused": {
        this.put(id, again ? { busy: false } : { busy: false, mistakes: out.mistakes, failed: out.mistakes.length ? undefined : out.text });
        this.saving.said.value = sayOf(label, out.text);
        return false;
      }
    }
  }

  yes(id: string) {
    const mark = this.drafts.peek().get(id)?.ask?.mark;
    return mark === undefined ? Promise.resolve(false) : this.save(id, [], mark);
  }

  no(id: string) {
    this.put(id, { ask: undefined });
  }

  private go(id: string, going: Going | null) {
    const next = new Map(this.going.peek());
    if (going) next.set(id, going);
    else next.delete(id);
    this.going.value = next;
  }

  /** remove asks whether to take the setting out, with what the daemon says to it. */
  async remove(subject: Subject) {
    const going: Going = { subject, mistakes: [], words: [], mark: this.saving.markOf(subject.file), busy: true };
    this.go(subject.id, going);
    try {
      const found = await this.check({ name: subject.name, person: subject.person, value: "", unset: true, rename: "" });
      this.go(subject.id, { ...going, busy: false, mistakes: found.mistakes, words: found.asks });
    } catch (e) {
      this.go(subject.id, { ...going, busy: false, mistakes: [plain(message(e))] });
    }
  }

  stay(id: string) {
    this.go(id, null);
  }

  /** removeNow takes it out. What it asked was read, so it is agreed to for the file as it then was. */
  async removeNow(id: string): Promise<boolean> {
    const g = this.going.peek().get(id);
    if (!g || g.busy) return false;
    this.go(id, { ...g, busy: true });
    const { name, person, file, was, label } = g.subject;
    const out = await this.saving.submit({ name, person, value: "", unset: true, rename: "", file, was, text: textOf, agreed: g.words.length ? g.mark : undefined });
    if (out.is === "done") {
      this.go(id, null);
      this.drop(id);
      this.note(id, []);
      this.note(g.subject.under, out.notes);
      this.saving.said.value = sayOf(label, "Taken out");
      return true;
    }
    if (out.is === "asks") this.go(id, { ...g, busy: false, words: out.words, mark: out.mark });
    else {
      const text = out.is === "stale" ? "It changed in the file meanwhile, so nothing was taken out." : out.text;
      this.go(id, { ...g, busy: false, mistakes: out.is === "refused" && out.mistakes.length ? out.mistakes : [plain(text)] });
    }
    return false;
  }
}
