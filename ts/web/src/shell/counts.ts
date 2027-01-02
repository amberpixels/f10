import { signal } from "@preact/signals";
import { useEffect } from "preact/hooks";

import { ourAgents } from "../agents/rows";
import { P } from "../api";
import { up } from "../servers";
import { caller, can } from "../session";
import type { Row } from "./pages";
import { api, boardChanged, dayChanged, keepProject, openAsks, ourAsks, project, serversOf } from "../store";

/** A number and the project it was read for, so none is shown for another. */
type Read = { project: string; n: number } | null;

const candidates = signal<Read>(null);

/** useCounts keeps the number of Tasks, which comes from saved data, with no call to the host. */
export function useCounts() {
  const proj = project.value;
  const c = caller.value;
  useEffect(() => {
    if (!proj || !can(c, P.candidates)) return;
    let asked = 0;
    const read = async () => {
      const mine = ++asked;
      try {
        const res = await api.day.getCandidates({ project: proj, query: "" });
        if (mine !== asked) return;
        candidates.value = { project: proj, n: res.candidates.filter((x) => !x.removed).length + res.more };
        keepProject(proj);
      } catch {
        if (mine === asked) candidates.value = null;
      }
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

/** asksWaiting is how many questions the bell counts. */
export const asksWaiting = () => ourAsks(openAsks.value)?.length ?? 0;

/** countOf is the number a row carries, with what it counts, and undefined for a row with none. */
export function countOf(page: Row["page"]): { n: number; label: string } | undefined {
  switch (page) {
    case "agents":
      return { n: ourAgents()?.reduce((n, g) => n + g.rows.length, 0) ?? 0, label: "agents" };
    case "tasks":
      return { n: of(candidates.value), label: "candidates" };
    case "apps": {
      const res = serversOf();
      return { n: res ? [...res.runs, ...res.shared].filter(up).length : 0, label: "up" };
    }
  }
  return undefined;
}
