import { useEffect, useState } from "preact/hooks";

import { route } from "../router";
import { runs as loadRuns, type RunInfo } from "./api";
import { Compare } from "./Compare";
import { Run } from "./Run";
import { Runs } from "./Runs";

/**
 * App opens the run the address names, or the pair when it names two. With none named, a source of one run
 * opens it, and a set lists its runs. A set of one opens straight into it,
 * because a list of one offers nothing to choose.
 */
export function App() {
  const [runs, setRuns] = useState<RunInfo[]>();
  const [error, setError] = useState<string>();

  useEffect(() => {
    loadRuns().then(setRuns, (e: Error) => setError(e.message));
  }, []);

  if (error) return <p class="note bad">{error}</p>;
  if (!runs) return <p class="note">loading…</p>;

  const named = route.value.q.get("run");
  const vs = route.value.q.get("vs");
  if (named && vs) return <Compare a={named} b={vs} />;
  if (named) return <Run run={named} info={runs.find((r) => r.id === named)} back={runs.length > 1} />;
  if (runs.length === 1) return <Run run={runs[0].id} info={runs[0]} back={false} />;
  if (runs.length === 0) return <p class="note">This folder holds no run to open.</p>;
  return <Runs runs={runs} />;
}
