import { type Moved, MovedState, type Record } from "../../../gen/f10/v1/records_pb";
import { ago, clockTime, dayWord } from "../format";

const count = (n: number, one: string) => `${n} ${n === 1 ? one : `${one}s`}`;

/** movedWords says how far the code has moved since a record was written, as `f10 explain list` does. */
export function movedWords(m: Moved | undefined): string {
  switch (m?.state) {
    case MovedState.COUNTED: {
      const since = m.commits > 0 ? `${count(m.commits, "commit")} since` : "Current";
      return m.branchGone ? `${since} on ${m.against}, its branch is gone` : since;
    }
    case MovedState.BRANCH_GONE:
      return "Its branch is gone";
    case MovedState.REWRITTEN:
      return "Its branch was rewritten since";
  }
  return m?.reason ? `Not known how far the code moved: ${m.reason}` : "Not known how far the code moved";
}

/** changedWords says that the code an explain names changed since. It says nothing where it names none, or where that is not known. */
export function changedWords(r: Pick<Record, "paths" | "moved">): string {
  return r.paths.length > 0 && r.moved?.state === MovedState.COUNTED && r.moved.commits > 0 ? "Its code changed since" : "";
}

/** titleOf is an explain's subject without the id of its own task, which stands beside it as a link. */
export function titleOf(r: Pick<Record, "subject" | "task">): string {
  const { subject, task } = r;
  if (!task || !subject.toLowerCase().startsWith(task.toLowerCase())) return subject;
  const rest = subject.slice(task.length);
  // FT-12 is no part of FT-120
  return /^[\s:-]+\S/.test(rest) ? rest.replace(/^[\s:-]+/, "") : subject;
}

/** datesOf is when each record was written, by its name. Two that say the same in a list get the time too. */
export function datesOf(records: Pick<Record, "name" | "subject" | "task" | "asked" | "written">[]): Map<string, string> {
  const said = (r: (typeof records)[number]) => [titleOf(r), r.task, r.asked].join("\n").toLowerCase();
  const count = new Map<string, number>();
  for (const r of records) count.set(said(r), (count.get(said(r)) ?? 0) + 1);
  return new Map(records.map((r) => [r.name, [ago(r.written), count.get(said(r))! > 1 && clockTime(r.written)].filter(Boolean).join(", ")]));
}

/** versionWords is one of an explain's versions: its date, its time and how much of it was read, where that is known. */
export function versionWords(r: Pick<Record, "written" | "read" | "beats">): string {
  const read = r.read > 0 && r.beats > 0 && (r.read >= r.beats ? "read whole" : `read ${r.read} of ${r.beats}`);
  return [r.written && dayWord(r.written), clockTime(r.written), read].filter(Boolean).join(", ");
}

/** rangeWords is the commits an audit read. */
export function rangeWords(r: Pick<Record, "base" | "commit">): string {
  const to = r.commit.slice(0, 7);
  if (!r.base) return "";
  if (r.base === "all") return to ? `Everything up to ${to}` : "Everything";
  const from = r.base.replace(/\b([0-9a-f]{7})[0-9a-f]{33}\b/g, "$1");
  return to ? `${from} to ${to}` : `From ${from}`;
}

/** countWords says how many findings an audit has. A number that would leave some out is not given. */
export function countWords(r: Pick<Record, "bugs" | "findings">): string {
  if (r.findings !== undefined) return r.findings > 0 ? count(r.findings, "finding") : "No findings";
  if (r.bugs !== undefined) return `${count(r.bugs, "bug")}, the rest not counted`;
  return "Findings not counted";
}
