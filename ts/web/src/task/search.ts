import { useEffect, useRef, useState } from "preact/hooks";

import type { FindTasksResponse, TaskRef } from "../../../gen/f10/v1/tasks_pb";
import { message } from "../api";
import type { PickRow } from "../kit/PickList";
import { api, rememberTitles } from "../store";

/** How long typing must pause before this machine is searched, and then before the tracker is asked by itself. */
const LOCAL_MS = 120;
const TRACKER_MS = 600;
/** The shortest text the tracker is asked for by itself. */
const AUTO_MIN = 2;

/** An Answer is what is known for one text. */
type Answer = {
  tasks: TaskRef[];
  /** The tracker's name in a sentence. */
  site: string;
  /** The id the text names, when no task of that id was found. */
  unread: string;
  /** The text is an address. */
  address?: boolean;
  /** How far the tracker was asked. */
  asked: "no" | "asking" | "yes" | "failed";
  error: string;
  /** This machine itself could not be searched. */
  broken?: boolean;
};

const ACT = "act";

/** rowsOf is the rows for an answer. The one that asks the tracker comes last, and first for an id: Enter on FT-99 must not open FT-990. */
export function rowsOf(a: Answer): PickRow[] {
  const tasks = a.tasks.map((t) => ({ id: t.id, title: t.title }));
  const act = (title: string, off = false): PickRow => ({ id: ACT, title, act: true, off });
  if (a.broken) return [act("Search again")];
  if (a.unread) {
    // an address may be of another repository, whose number says nothing of the task here
    const what = a.address ? "this address" : a.unread;
    const none = a.address ? "This address is no task of this project" : `No task ${a.unread} in ${a.site}`;
    const read = `Read ${what} from ${a.site}`;
    const row = { no: act(read), asking: act(`Reading ${what} from ${a.site}…`, true), failed: act(`${read} again`), yes: act(none, true) };
    return [row[a.asked], ...tasks];
  }
  const search = `Search ${a.site}`;
  const row = { no: act(tasks.length ? `${search} too` : search), asking: act(`Asking ${a.site}…`, true), failed: act(`${search} again`), yes: undefined };
  return row[a.asked] ? [...tasks, row[a.asked]!] : tasks;
}

/** noteOf is the line under the rows: what failed, or that nothing was found. */
export function noteOf(a: Answer): string {
  if (a.broken) return `The tasks were not searched: ${a.error}`;
  if (a.asked === "failed") return `Could not ask ${a.site}: ${a.error}`;
  if (a.tasks.length || a.unread) return "";
  return a.asked === "yes" ? `No open task in ${a.site} matches. A closed one opens by its id.` : "No task read on this machine matches.";
}

/**
 * useTaskSearch finds the tasks text names, by words or by an id, among those
 * this machine has read. The tracker limits its searches, so it is asked by
 * itself only when nothing here matches and the typing has paused. Otherwise
 * the row for it asks. While on, it is asked once per text, so going back a
 * letter asks nothing again. An answer to an older text is dropped.
 * only leaves tasks out, as if nobody had them.
 */
export function useTaskSearch(project: string, text: string, on: boolean, only: (t: TaskRef) => boolean = () => true) {
  const q = text.trim();
  const known = useRef(new Map<string, Answer>());
  const [, draw] = useState(0);
  const waiting = useRef<{ timer: ReturnType<typeof setTimeout>; run: () => void } | null>(null);
  const call = useRef<AbortController | null>(null);
  const last = useRef<Answer | null>(null);

  const keep = (text: string, a: Answer) => {
    known.current.set(text, a);
    draw((n) => n + 1);
  };
  const wait = (ms: number, run: () => void) => {
    const go = () => {
      waiting.current = null;
      run();
    };
    waiting.current = { timer: setTimeout(go, ms), run: go };
  };
  const find = async (tracker: boolean): Promise<FindTasksResponse | Error | undefined> => {
    const mine = new AbortController();
    call.current = mine;
    try {
      const res = await api.tasks.findTasks({ project, query: q, tracker }, { signal: mine.signal });
      if (mine.signal.aborted) return undefined;
      rememberTitles(project, res.tasks);
      return { ...res, tasks: res.tasks.filter(only) };
    } catch (e) {
      return mine.signal.aborted ? undefined : new Error(message(e));
    }
  };

  const ask = async () => {
    const was = known.current.get(q);
    if (was?.broken) {
      known.current.delete(q);
      return local();
    }
    if (!was || was.asked === "asking" || was.asked === "yes") return;
    keep(q, { ...was, asked: "asking", error: "" });
    const res = await find(true);
    if (!res) return;
    if (res instanceof Error) return keep(q, { ...was, asked: "failed", error: res.message });
    const read = res.tasks.some((t) => t.id.toUpperCase() === was.unread.toUpperCase());
    keep(q, { ...was, tasks: res.tasks, unread: read ? "" : was.unread, asked: "yes", error: "" });
  };

  const autoAsk = () => {
    const a = known.current.get(q);
    if (a && a.asked === "no" && !a.broken && a.tasks.length === 0 && q.length >= AUTO_MIN) wait(TRACKER_MS, () => void ask());
  };

  const local = async () => {
    const res = await find(false);
    if (!res) return;
    if (res instanceof Error) return keep(q, { tasks: [], site: "", unread: "", asked: "no", error: res.message, broken: true });
    keep(q, { tasks: res.tasks, site: res.tracker || "the tracker", unread: res.unread, address: q.includes("://"), asked: "no", error: "" });
    autoAsk();
  };

  // before the search below, which looks in it
  useEffect(() => {
    known.current.clear();
    last.current = null;
  }, [project, on]);

  useEffect(() => {
    if (!on || !q) return;
    const a = known.current.get(q);
    if (!a || a.broken) wait(LOCAL_MS, () => void local());
    else autoAsk();
    return () => {
      clearTimeout(waiting.current?.timer);
      waiting.current = null;
      call.current?.abort();
      const left = known.current.get(q);
      if (left?.asked === "asking") known.current.set(q, { ...left, asked: "no" });
    };
  }, [project, q, on]);

  const now = q ? known.current.get(q) : undefined;
  // the rows of the text before stay drawn until this one's are in, so that the list does not blink
  if (now) last.current = now;
  else if (!q) last.current = null;
  return {
    /** What to draw, null for nothing yet. */
    shown: now ?? last.current,
    /** Whether shown is the answer to the text as it is. */
    settled: !q || !!now,
    ask: () => void ask(),
    /** hurry makes the search that waits for a pause now. */
    hurry: () => {
      const next = waiting.current;
      if (!next) return;
      clearTimeout(next.timer);
      next.run();
    },
  };
}
