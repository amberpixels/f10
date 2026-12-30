import { useEffect, useRef, useState } from "preact/hooks";

import { AnswerSource, type Ask } from "../../../gen/agents/v1/asks_pb";
import { ago } from "../format";
import { SidePanel } from "../kit/SidePanel";
import { onBack, onLink } from "../router";
import { cap } from "../task/progress";
import "../task/row.css";
import "./answered.css";
import { AnsweredAsk } from "./AnsweredAsk";
import { askKey } from "./drafts";
import { answeredWhere, firstQuestion, said } from "./words";

/** AnsweredRows is answered questions, a row each. A row opens its question over the page. named says the task too, where a list holds several. */
export function AnsweredRows({ asks, named }: { asks: Ask[]; named?: boolean }) {
  // the panel keeps the ask it was opened with, so a live read never swaps it
  const [open, setOpen] = useState<Ask | null>(null);
  const last = useRef<Ask | null>(null);
  if (open) last.current = open;
  // on a phone the panel looks like a page, so Back closes it
  useEffect(() => {
    if (!open) return;
    return onBack(() => {
      setOpen(null);
      return true;
    });
  }, [open]);

  return (
    <>
      <ul class="f-tasks f-answeredrows">
        {asks.map((a) => (
          <li key={askKey(a)} class="f-row">
            <button type="button" aria-haspopup="dialog" onClick={() => setOpen(a)}>
              <b>{firstQuestion(a)}</b>
              <span class="f-muted said">{said(a)}</span>
              <span class="where">
                {[named && (a.labels.task || cap(a.labels.run ?? "") || a.agent), ago(a.answeredAt), answeredWhere(a)].filter(Boolean).join(", ")}
              </span>
              {!a.deliveredAt && a.answeredBy !== AnswerSource.CANCELLED && <span class="f-warn">Not delivered to the agent yet</span>}
            </button>
          </li>
        ))}
      </ul>
      {/* it stays mounted, so that closing gives the focus back to the row */}
      <SidePanel title={last.current?.answeredBy === AnswerSource.CANCELLED ? "A question that closed" : "An answered question"} open={!!open} onClose={() => setOpen(null)}>
        {/* the panel is drawn outside the frame, whose own handler keeps links in the app */}
        <div
          onClick={(e) => {
            onLink(e);
            if ((e.target as Element).closest("a")) setOpen(null);
          }}
        >
          {last.current && <AnsweredAsk ask={last.current} />}
        </div>
      </SidePanel>
    </>
  );
}
