import { signal } from "@preact/signals";
import { useEffect } from "preact/hooks";

import { DayTaskState } from "../../../gen/f10/v1/day_pb";
import { readNow } from "../now/read";
import { ourAgents } from "../agents/rows";
import { P } from "../api";
import { up } from "../servers";
import { caller, can } from "../session";
import type { Tab } from "./pages";
import { api, boardChanged, dayChanged, keepProject, openAsks, ourAsks, project, serversOf } from "../store";

/** A number and the project it was read for, so none is shown for another. */
type Read = { project: string; n: number } | null;

const open = signal<Read>(null);
const candidates = signal<Read>(null);

/** useCounts keeps the numbers of Now and Candidates, which come from saved data, with no call to the host. */
export function useCounts() {
  const proj = project.value;
  const c = caller.value;
  useEffect(() => {
    if (!proj) return;
    let asked = 0;
    const read = async () => {
      const mine = ++asked;
      const keep = async (to: typeof open, count: () => Promise<number>) => {
        try {
          const n = await count();
          if (mine !== asked) return;
          to.value = { project: proj, n };
          keepProject(proj);
        } catch {
          if (mine === asked) to.value = null;
        }
      };
      if (can(c, P.now))
        void keep(open, async () => {
          const now = await readNow(proj, false);
          return now?.tasks.filter((t) => t.state === DayTaskState.PLANNED).length ?? 0;
        });
      if (can(c, P.candidates))
        void keep(candidates, async () => {
          const res = await api.day.getCandidates({ project: proj, query: "" });
          return res.candidates.filter((x) => !x.removed).length + res.more;
        });
    };
    void read();
    // a signal calls its subscriber once on subscribing, which is no change
    let ready = false;
    const again = () => {
      if (ready) void read();
    };
    const stops = [dayChanged.subscribe(again), boardChanged.subscribe(again)];
    ready = true;
    return () => {
      asked = -1;
      for (const stop of stops) stop();
    };
  }, [proj, c]);
}

const of = (r: Read) => (r?.project === project.value ? r.n : 0);

/** countOf is the number a tab carries, with what it counts, and undefined for a tab with none. */
export function countOf(page: Tab["page"]): { n: number; label: string; you?: boolean } | undefined {
  switch (page) {
    case "now":
      return { n: of(open.value), label: "open tasks" };
    case "inbox":
      return { n: ourAsks(openAsks.value)?.length ?? 0, label: "waiting for your answer", you: true };
    case "agents":
      return { n: ourAgents()?.reduce((n, g) => n + g.rows.length, 0) ?? 0, label: "agents" };
    case "candidates":
      return { n: of(candidates.value), label: "candidates" };
    case "servers": {
      const res = serversOf();
      return { n: res ? [...res.runs, ...res.shared].filter(up).length : 0, label: "up" };
    }
  }
  return undefined;
}
