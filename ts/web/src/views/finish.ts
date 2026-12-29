import { useRef, useState } from "preact/hooks";

import { CardActionKind } from "../../../gen/f10/v1/artifacts_pb";
import { refusal } from "../api";
import { api, refreshRuns } from "../store";
import { type Finishing, offers } from "../today/DayFinish";

/**
 * useFinish holds one finish for a page. open asks the daemon what the
 * finish would do now, and confirm sends it, naming the head that was
 * shown. So a push made meanwhile is refused, not merged unseen. The state
 * is the page's: a finish can merge, take its row away and fail after that.
 */
export function useFinish(project: string, done: (task: string, said: string) => void) {
  const [finishing, setFinishing] = useState<Finishing | null>(null);
  const now = useRef(finishing);
  const put = (f: Finishing | null) => {
    now.current = f;
    setFinishing(f);
  };
  // the answer to a look that was closed, or replaced by another, is dropped
  const asked = useRef(0);

  /** open looks at what a finish of task would do now, and looks again when that is on the page already. */
  const open = async (task: string) => {
    const was = now.current;
    if (was?.busy) return;
    const mine = ++asked.current;
    const same = was?.task === task ? was : null;
    const at: Finishing = { task, card: same?.card ?? null, preview: same?.preview ?? null, looking: true, busy: false, error: null };
    put(at);
    const seen = (f: Partial<Finishing>) => mine === asked.current && put({ ...at, preview: null, looking: false, ...f });
    let card = at.card;
    try {
      card = (await api.artifacts.getTaskCard({ project, task })).card ?? null;
      if (mine !== asked.current) return;
      if (!card) return void seen({ card, error: { reason: "The task could not be read.", fix: "" } });
      if (!offers(card, CardActionKind.FINISH)) return void seen({ card });
      const { preview } = await api.runs.finish({ project, task, preview: true });
      if (preview) seen({ card, preview });
      else seen({ card, error: { reason: "The daemon did not say what a finish would do.", fix: "" } });
    } catch (e) {
      seen({ card, error: refusal(e) });
    }
  };

  const close = () => {
    if (now.current?.busy) return;
    asked.current++;
    put(null);
  };

  const confirm = async () => {
    const f = now.current;
    if (!f?.preview || f.busy) return;
    put({ ...f, busy: true, error: null });
    try {
      const r = await api.runs.finish({ project, task: f.task, confirmHead: f.preview.head });
      put(null);
      done(f.task, r.commit ? `Finished. Merged as ${r.commit.slice(0, 7)}.` : "Finished.");
    } catch (e) {
      put({ ...f, busy: false, error: refusal(e) });
    } finally {
      void refreshRuns();
    }
  };

  return { finishing, open, close, confirm };
}
