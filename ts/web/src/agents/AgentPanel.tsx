import { useEffect, useRef } from "preact/hooks";

import { P } from "../api";
import { Notice } from "../kit/Notice";
import { Panel } from "../kit/Panel";
import { Skeleton } from "../kit/Skeleton";
import { caller, can } from "../session";
import { api } from "../store";
import { TaskLink } from "../task/links";
import { MessageBox } from "../task/MessageBox";
import { Mark } from "../task/Mover";
import { useRun } from "../views/runRead";
import "./agentpanel.css";
import { AskCard } from "./AskCard";
import { askKey } from "./drafts";
import { Flow } from "./Flow";
import { type AgentRow, STATES } from "./rows";
import { agentName, flowOf, HELD, nowOf, titleOf } from "./words";

/**
 * AgentPanel is one agent, with the steps of its flow and a box to message it.
 * An agent that asks shows its question in the box's place, unless this device
 * may only message it. The page holds the text.
 */
export function AgentPanel(props: { row: AgentRow; text: string; onText: (text: string) => void; onSent: (text: string) => void }) {
  const { row, text, onText, onSent } = props;
  const c = caller.value;
  const read = useRun(row.root, row.task);
  const steps = read?.status ? flowOf(read.status, !!row.ask || row.status === "waiting") : [];
  const { title, side } = STATES[row.status];
  // the card goes once its answer was taken, and the focus with it
  const box = useRef<HTMLDivElement>(null);
  const asked = row.ask && askKey(row.ask);
  const before = useRef(asked);
  useEffect(() => {
    const gone = before.current && before.current !== asked;
    before.current = asked;
    if (gone && document.activeElement === document.body) box.current?.querySelector<HTMLElement>("h2")?.focus();
  }, [asked]);

  const answers = !!row.ask && can(c, P.answerAsk);
  return (
    <div ref={box} class="f-agentpanel">
      <Panel>
        <div>
          <h2 tabIndex={-1}>
            {row.task ? <TaskLink task={{ id: row.task, title: titleOf(row) }} project={row.root} opens="over" /> : titleOf(row)}
          </h2>
          <p class="state">
            <Mark side={side} />
            <span class={`f-${side}`}>
              {title}: {nowOf(row)}
            </span>
          </p>
        </div>
        {row.task && !read && can(c, P.status) && <Skeleton of="text" rows={2} label="Loading its flow" />}
        {read?.error && <Notice tone="bad">Its flow was not read: {read.error}</Notice>}
        {steps.length > 0 && <Flow steps={steps} />}
        {!answers && can(c, P.sendText) && (
          <MessageBox
            label={`Message to ${agentName(row)}`}
            placeholder={`Tell ${agentName(row)} something`}
            value={text}
            project={row.root}
            held={row.status === "waiting" ? HELD : undefined}
            onInput={onText}
            send={async (said) => {
              await api.agents.sendText({ name: row.name, text: said, submit: true });
              onSent(said);
              return "Sent.";
            }}
          />
        )}
      </Panel>
      {row.ask && <AskCard key={asked} ask={row.ask} />}
    </div>
  );
}
