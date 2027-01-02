import { useEffect, useRef, useState } from "preact/hooks";

import { AgentList } from "../agents/AgentList";
import { AgentPanel } from "../agents/AgentPanel";
import { LostDrafts } from "../agents/AskCards";
import { useDrafts } from "../agents/drafts";
import { type AgentRow, groupsOf, ourAgents } from "../agents/rows";
import { agentName, countLine } from "../agents/words";
import { P } from "../api";
import { Button } from "../kit/Button";
import { EmptyState } from "../kit/EmptyState";
import { Notice } from "../kit/Notice";
import { Skeleton } from "../kit/Skeleton";
import { back as goBack, navigate, rename } from "../router";
import { caller, can } from "../session";
import { onPhone, useFull } from "../shell/full";
import { PageHead } from "../shell/PageHead";
import { address, agents, agentsError, askProject, asksError, hrefTo, openAsks, ours, project, refreshAgents, refreshSkills, sameProject } from "../store";
import { cap } from "../task/progress";
import { useUnsent } from "../unsent";

// an agent's idle or working status raises no event, so the screen polls
const pollMs = 10_000;

/**
 * useChosen is the agent the panel shows: the one the address names, else the
 * one it showed last, else the first that needs you or is the project's own.
 * It is gone only once two reads in a row lack it, because the host loses
 * sight of an agent for a moment after an answer.
 * Until ready the first is not held, since the asks may put another one there.
 */
function useChosen(rows: AgentRow[], addressed: string, ready: boolean): AgentRow | undefined {
  const last = useRef<AgentRow | undefined>(undefined);
  const seen = useRef<{ read: unknown; missed: number }>({ read: null, missed: 0 });
  if (seen.current.read !== agents.value) {
    const there = rows.some((r) => r.pane === last.current?.pane);
    seen.current = { read: agents.value, missed: there ? 0 : seen.current.missed + 1 };
  }
  const find = (pane: string | undefined) => {
    if (!pane) return undefined;
    const row = rows.find((r) => r.pane === pane);
    if (row) return row;
    return last.current?.pane === pane && seen.current.missed < 2 ? last.current : undefined;
  };
  const first = rows.find((r) => r.status === "blocked" || sameProject(r.root, project.value)) ?? rows[0];
  const held = find(addressed) ?? find(last.current?.pane);
  if (!held && !ready) return first;
  last.current = held ?? first;
  return last.current;
}

export function Agents() {
  useEffect(() => {
    const read = () => {
      void refreshAgents();
      void refreshSkills();
    };
    read();
    const t = setInterval(read, pollMs);
    return () => clearInterval(t);
  }, []);
  // the messages being written, by the pane of the agent each is for, with the agent as a notice names it
  const [texts, setTexts] = useState<Record<string, { who: string; text: string }>>({});
  const write = (pane: string, who: string, text: string) => setTexts((was) => ({ ...was, [pane]: { who, text } }));
  const drop = (pane: string) => setTexts(({ [pane]: _, ...rest }) => rest);
  useUnsent(Object.values(texts).some((t) => t.text.trim()));
  useDrafts();

  const all = ourAgents();
  const groups = all ? groupsOf(all, project.value) : [];
  const rows = groups.flatMap((g) => g.rows);
  const addressed = address.value.q.get("a") ?? "";
  const ready = openAsks.value !== null || !!asksError.value || !can(caller.value, P.listAsks);
  const chosen = useChosen(rows, addressed, ready);
  // on a phone the panel is up only for an agent the address names
  const one = !!chosen && chosen.pane === addressed;
  useFull(one);

  const page = useRef<HTMLDivElement>(null);
  /** The agent whose panel was opened from the list, over an entry of its own in the history. */
  const opened = useRef("");
  const was = useRef(one);
  useEffect(() => {
    if (was.current === one) return;
    was.current = one;
    if (!onPhone()) return;
    const to = one ? ".panel h2" : `[data-pane="${CSS.escape(opened.current)}"]`;
    page.current?.querySelector<HTMLElement>(to)?.focus();
  }, [one]);

  // the agent the address names is gone: it names the next one, or the panel would jump back under a new message
  const gone = !!all && !!chosen && !!addressed && !one;
  useEffect(() => {
    if (gone && !onPhone()) rename(at(chosen.pane));
  }, [gone, chosen?.pane]);
  // text for an agent that left has no box to stand in
  const orphans = all ? Object.entries(texts).filter(([pane, t]) => t.text.trim() && pane !== chosen?.pane && !rows.some((r) => r.pane === pane)) : [];

  // the rest of the address stays as it came, so that a move between the list and a panel is told from leaving
  const at = (pane = "") => hrefTo(project.value, { page: "agents" }, { ...Object.fromEntries(address.value.q), a: pane }) ?? "/";
  const choose = (pane: string) => {
    if (!onPhone()) return rename(at(pane));
    opened.current = pane;
    navigate(at(pane));
  };
  const back = () => {
    if (opened.current === addressed) goBack();
    else {
      opened.current = addressed;
      rename(at());
    }
  };

  return (
    <div ref={page} class={one ? "f-agentpage one" : "f-agentpage"}>
      <PageHead title="Agents" line={all ? countLine(rows) : !agentsError.value && <Skeleton of="line" quiet />} />
      <div class="f-asks">
        {agentsError.value && <Notice tone="bad">The agents were not read: {agentsError.value}</Notice>}
        <LostDrafts of={(a) => ours(askProject(a))} />
        {orphans.map(([pane, t]) => (
          <Notice key={pane} tone="warn" fix={`You wrote: ${t.text.trim()}`} action={<Button onClick={() => drop(pane)}>Dismiss</Button>}>
            {cap(t.who)} is gone. Your message was not sent.
          </Notice>
        ))}
      </div>
      {!all && !agentsError.value && (
        <div class="f-agents">
          <div class="list">
            <Skeleton of="tasks" head ends={[]} />
          </div>
          <div class="panel">
            <Skeleton of="panel" quiet />
          </div>
        </div>
      )}
      {all && !chosen && (
        <EmptyState title="No agent is running">An agent shows here once a task is started, or a session opened in the project.</EmptyState>
      )}
      {chosen && (
        <div class="f-agents">
          <div class="list">
            <AgentList groups={groups} chosen={one || !onPhone() ? chosen.pane : ""} onChoose={choose} />
          </div>
          <div class="panel">
            <span class="back">
              <Button icon="left" onClick={back}>
                All agents
              </Button>
            </span>
            <AgentPanel
              key={chosen.pane}
              row={chosen}
              text={texts[chosen.pane]?.text ?? ""}
              onText={(t) => write(chosen.pane, agentName(chosen), t)}
              // what was typed on while it was being sent stays
              onSent={(t) => setTexts((was) => (was[chosen.pane]?.text === t ? { ...was, [chosen.pane]: { ...was[chosen.pane], text: "" } } : was))}
            />
          </div>
        </div>
      )}
    </div>
  );
}
