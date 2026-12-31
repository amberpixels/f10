import { signal } from "@preact/signals";
import { Code, ConnectError } from "@connectrpc/connect";

import { type ChangeSettingResponse, type SettingEntry, type SettingMistake, type SettingRefused, SettingRefusedSchema, type Settings } from "../../../gen/f10/v1/projects_pb";
import { message } from "../api";

/** What to do to a setting: give it a value, or take it out of its file. */
export type To = { value: string } | { unset: true };

type Question = { words: string[]; to: To; mark: string; undo: boolean };

/** How a setting stands beside its value. */
export type Row = {
  /** How many of its changes are on their way. */
  busy: number;
  /** The last value asked for, until every change is answered. */
  wanted?: string;
  /** What is typed and not saved, and the value the typing began over. */
  draft?: string;
  over?: string;
  /** The text the daemon refused, which leaving the field again does not send again. */
  refused?: string;
  error?: string;
  /** The refused change may go through later as it is. */
  again?: To;
  notes: string[];
  ask?: Question;
  /** Just saved: the value it then had, and how to take it back. */
  saved?: { as: string; undo: To };
};

const NOTHING: Row = { busy: 0, notes: [] };

/** idOf names an entry: a setting can be the project's and the person's. */
export const idOf = (e: { name: string; person: boolean }) => `${e.person ? "person" : "project"} ${e.name}`;

/** conflictOf says that a setting changed under what is typed. */
export const conflictOf = (e: SettingEntry) => `It changed in the file while you typed. The file now has ${e.value || "nothing"}.`;

export type Calls = {
  read: () => Promise<Settings | undefined>;
  change: (req: { name: string; person: boolean; value: string; unset: boolean; mark: string; agreed: boolean; rename?: string }) => Promise<ChangeSettingResponse>;
};

/** What a form sends: a value whole, for a file that may have changed since. */
export type Whole = {
  name: string; person: boolean; value: string; unset: boolean; rename: string; file: string;
  /** What the file said of the setting when the form began, and how to read that off an entry. */
  was: string;
  text: (e: SettingEntry | undefined) => string;
  /** The mark of the file whose question was answered with a yes. */
  agreed?: string;
};

export type Outcome =
  | { is: "done"; entry?: SettingEntry; notes: string[] }
  | { is: "asks"; words: string[]; mark: string }
  | { is: "stale" }
  | { is: "refused"; text: string; mistakes: SettingMistake[] };

/** sayOf is what a screen reader is told of a setting. */
export const sayOf = (label: string, what: string) => `${label}: ${what}`;

const refusedOf = (e: unknown): { code: Code; detail?: SettingRefused } => {
  const ce = ConnectError.from(e);
  return { code: ce.code, detail: ce.findDetails(SettingRefusedSchema)[0] };
};

/**
 * Saving holds the settings the page shows and what is on its way to their
 * files. It draws nothing. A control shows the daemon's answer and never a
 * wish, so one that asks first has not moved yet.
 */
export class Saving {
  readonly settings = signal<Settings | null>(null);
  readonly error = signal("");
  readonly rows = signal<ReadonlyMap<string, Row>>(new Map());
  /** What a screen reader is told of the last change. */
  readonly said = signal("");

  private readonly marks = new Map<string, string>();
  /** The last change of each file: the next one waits for it, since it needs the mark that one leaves. */
  private readonly queue = new Map<string, Promise<void>>();
  private pending = 0;
  private reads = 0;

  constructor(private readonly calls: Calls) {}

  row = (id: string): Row => this.rows.value.get(id) ?? NOTHING;

  entry = (id: string): SettingEntry | undefined => this.settings.peek()?.entries.find((e) => idOf(e) === id);

  private patch(id: string, change: Partial<Row>) {
    this.rows.value = new Map(this.rows.peek()).set(id, { ...(this.rows.peek().get(id) ?? NOTHING), ...change });
  }

  private put(entry: SettingEntry) {
    const s = this.settings.peek();
    if (s) this.settings.value = { ...s, entries: s.entries.map((e) => (idOf(e) === idOf(entry) ? entry : e)) };
  }

  /** read takes the settings anew. One that a change overtook is dropped, and the change is followed by a read of its own. */
  async read(): Promise<void> {
    if (this.pending) return;
    const mine = ++this.reads;
    let s: Settings | undefined;
    let failed = "";
    try {
      s = await this.calls.read();
    } catch (e) {
      failed = message(e);
    }
    if (mine !== this.reads) return;
    this.error.value = failed;
    if (failed) return;
    const before = [...this.rows.peek().keys()].filter((id) => this.conflict(id));
    for (const m of s?.marks ?? []) this.marks.set(m.file, m.mark);
    this.settings.value = s ?? null;
    for (const [id, row] of this.rows.peek()) {
      // an undo would take back what somebody wrote since
      if (row.saved && this.entry(id)?.value !== row.saved.as) this.patch(id, { saved: undefined, notes: [] });
      if (this.conflict(id) && !before.includes(id)) this.tell(id);
    }
  }

  /** conflict says the setting changed in its file while somebody typed another value. */
  conflict(id: string): boolean {
    const { draft, over, busy } = this.row(id);
    const now = this.entry(id)?.value;
    return draft !== undefined && !busy && over !== now && draft !== now;
  }

  /** tell says a conflict to a screen reader, whose person may be in another field by now. */
  private tell(id: string) {
    const e = this.entry(id);
    if (e) this.said.value = `${e.label}: ${conflictOf(e)}`;
  }

  type(id: string, draft: string) {
    // typed back to what it was, there is nothing to save
    if (!this.row(id).busy && draft === (this.entry(id)?.value ?? "")) return this.drop(id);
    this.patch(id, { draft, over: this.row(id).over ?? this.entry(id)?.value ?? "", error: undefined, again: undefined });
  }

  private drop(id: string) {
    this.patch(id, { draft: undefined, over: undefined, refused: undefined, error: undefined, again: undefined });
  }

  /** commit saves what is typed once the field is left. One the file changed under waits for the person's word. */
  commit(id: string) {
    const { draft, refused } = this.row(id);
    if (draft === undefined || draft === refused) return;
    if (this.conflict(id)) return this.tell(id);
    if (draft === (this.entry(id)?.value ?? "")) return this.drop(id);
    this.change(id, { value: draft });
  }

  /** keepMine saves the typed text over what the file has now. */
  keepMine(id: string) {
    const { draft } = this.row(id);
    if (draft === undefined) return;
    this.patch(id, { over: this.entry(id)?.value ?? "" });
    this.change(id, { value: draft });
  }

  /** useFile lets the typed text go. */
  useFile(id: string) {
    this.drop(id);
  }

  change(id: string, to: To) {
    this.send(id, to, false);
  }

  undo(id: string) {
    const { saved } = this.row(id);
    if (saved) this.send(id, saved.undo, true);
  }

  yes(id: string) {
    const { ask } = this.row(id);
    if (ask) this.send(id, ask.to, ask.undo, ask.mark);
  }

  no(id: string) {
    this.patch(id, { ask: undefined });
  }

  /** unsaved says some typed text is in no file yet. */
  unsaved(): boolean {
    return [...this.rows.value].some(([id, r]) => r.draft !== undefined && r.draft !== (this.entry(id)?.value ?? ""));
  }

  /** wrong says a setting holds a value that was refused. */
  wrong = (id: string) => !!this.row(id).error;

  private send(id: string, to: To, undo: boolean, agreedAt?: string) {
    const file = this.entry(id)?.writes;
    if (file === undefined) return;
    this.said.value = "";
    this.patch(id, {
      busy: this.row(id).busy + 1, wanted: "value" in to ? to.value : undefined,
      error: undefined, again: undefined, notes: [], ask: undefined, saved: undefined,
    });
    this.pending++;
    // a read under way began before this change, so it must not land after it
    this.reads++;
    const before = this.queue.get(file) ?? Promise.resolve();
    const mine = before.then(() => this.write(id, file, to, undo, agreedAt));
    this.queue.set(file, mine);
    void mine.finally(() => {
      this.pending--;
      const busy = this.row(id).busy - 1;
      this.patch(id, busy ? { busy } : { busy, wanted: undefined });
      // another setting may count now, or no longer
      if (!this.pending) void this.read();
    });
  }

  private async write(id: string, file: string, to: To, undo: boolean, agreedAt?: string) {
    const label = this.entry(id)?.label ?? "";
    for (let tries = 0; ; tries++) {
      const shown = this.entry(id);
      if (!shown) return;
      const mark = this.markOf(file);
      try {
        const res = await this.calls.change({
          name: shown.name, person: shown.person,
          value: "value" in to ? to.value : "", unset: "unset" in to, mark,
          // the question's words came from the whole file, so a yes is for that file alone
          agreed: agreedAt !== undefined && agreedAt === mark,
        });
        return this.done(id, label, to, undo, res);
      } catch (e) {
        const { code, detail } = refusedOf(e);
        if (code === Code.Aborted && detail?.mark) {
          this.marks.set(file, detail.mark.mark);
          const same = detail.now?.value === shown.value;
          if (detail.now) this.put(detail.now);
          // only something else in the file changed
          if (same && !tries) continue;
          if (this.row(id).draft === undefined) this.refuse(id, label, "It changed in the file meanwhile, so nothing was saved. This is what the file has now.");
          else this.tell(id);
          return;
        }
        if (code === Code.FailedPrecondition && detail?.asks.length) {
          return this.patch(id, { ask: { words: detail.asks, to, mark, undo } });
        }
        const typed = this.row(id).draft;
        this.refuse(id, label, message(e));
        if (typed !== undefined) this.patch(id, code === Code.InvalidArgument ? { refused: typed } : { again: to });
        return;
      }
    }
  }

  markOf = (file: string) => this.marks.get(file) ?? "";

  /** submit sends a form's value in its turn, and says what came of it. */
  submit(w: Whole): Promise<Outcome> {
    this.said.value = "";
    this.pending++;
    this.reads++;
    const before = this.queue.get(w.file) ?? Promise.resolve();
    const mine = before.then(() => this.hand(w));
    this.queue.set(w.file, mine.then(() => {}));
    return mine.finally(async () => {
      this.pending--;
      // the form goes when its value is on the page, not before
      if (!this.pending) await this.read();
    });
  }

  private async hand(w: Whole): Promise<Outcome> {
    const { name, person, value, unset, rename, file } = w;
    for (let tries = 0; ; tries++) {
      const mark = this.markOf(file);
      try {
        const res = await this.calls.change({ name, person, value, unset, rename, mark, agreed: w.agreed !== undefined && w.agreed === mark });
        if (res.mark) this.marks.set(res.mark.file, res.mark.mark);
        return { is: "done", entry: res.entry, notes: res.notes };
      } catch (e) {
        const { code, detail } = refusedOf(e);
        if (code === Code.Aborted && detail?.mark) {
          this.marks.set(file, detail.mark.mark);
          if (!tries && w.text(detail.now) === w.was) continue;
          return { is: "stale" };
        }
        if (code === Code.FailedPrecondition && detail?.asks.length) return { is: "asks", words: detail.asks, mark };
        return { is: "refused", text: message(e), mistakes: detail?.mistakes ?? [] };
      }
    }
  }

  private refuse(id: string, label: string, error: string) {
    this.patch(id, { error });
    this.said.value = `${label}: ${error}`;
  }

  private done(id: string, label: string, to: To, undo: boolean, res: ChangeSettingResponse) {
    if (res.mark) this.marks.set(res.mark.file, res.mark.mark);
    if (res.entry) this.put(res.entry);
    // more may have been typed since it was sent
    const { draft } = this.row(id);
    if (draft !== undefined && (!("value" in to) || draft === to.value)) this.drop(id);
    else if (draft !== undefined) this.patch(id, { over: res.entry?.value ?? "" });
    this.patch(id, { notes: res.notes });
    if (!res.written) return;
    if (!undo) this.patch(id, { saved: { as: res.entry?.value ?? "", undo: res.wasSet ? { value: res.old } : { unset: true } } });
    this.said.value = `${label}: ${undo ? "Undone" : "Saved"}`;
  }
}
