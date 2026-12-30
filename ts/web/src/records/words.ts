import { type Moved, MovedState, type Record } from "../../../gen/f10/v1/records_pb";
import { ago } from "../format";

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

/** whenWords is when a record was written and how far the code has moved since, as one line of a list. */
export function whenWords(r: Pick<Record, "written" | "moved">): string {
  const moved = movedWords(r.moved);
  return [ago(r.written), moved.charAt(0).toLowerCase() + moved.slice(1)].filter(Boolean).join(", ");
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
