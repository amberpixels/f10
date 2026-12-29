import { useEffect, useRef, useState } from "preact/hooks";

import { AgentList } from "../agents/AgentList";
import { AgentPanel } from "../agents/AgentPanel";
import { LostDrafts } from "../agents/AskCards";
import { useDrafts } from "../agents/drafts";
import { type AgentRow, groupsOf, ourAgents } from "../agents/rows";
import { countLine } from "../agents/words";
import { Button } from "../kit/Button";
import { EmptyState } from "../kit/EmptyState";
import { Notice } from "../kit/Notice";
import { href, navigate, rename, route } from "../router";
import { onPhone, useFull } from "../shell/full";
import { PageHead } from "../shell/PageHead";
import { agents, agentsError, askProject, ours, project, refreshAgents } from "../store";
import { useUnsent } from "../unsent";

// an agent's idle or working status raises no event, so the screen polls
const pollMs = 10_000;

/**
 * useChosen is the agent the panel shows: the one the address names, else the
 * one it showed last, else the first. A poll that reorders the list never
 * swaps it, and it is gone only once two reads in a row lack it, because the
 * host loses sight of an agent for a moment after an answer.
 */
function useChosen(rows: AgentRow[], addressed: string): AgentRow | undefined {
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
  last.current = find(addressed) ?? find(last.current?.pane) ?? rows[0];
  return last.current;
}

export function Agents() {
  useEffect(() => {
    void refreshAgents();
    const t = setInterval(() => void refreshAgents(), pollMs);
    return () => clearInterval(t);
  }, []);
  // the messages being written, by the pane of the agent each is for
  const [texts, setTexts] = useState<Record<string, string>>({});
  useUnsent(Object.values(texts).some((t) => t.trim()));
  useDrafts();

  const all = ourAgents();
  const groups = all ? groupsOf(all, project.value) : [];
  const rows = groups.flatMap((g) => g.rows);
  const addressed = route.value.q.get("a") ?? "";
  const chosen = useChosen(rows, addressed);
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

  const at = (pane?: string) => href("/agents", { p: project.value, a: pane });
  const choose = (pane: string) => {
    if (!onPhone()) return rename(at(pane));
    opened.current = pane;
    navigate(at(pane));
  };
  const back = () => {
    if (opened.current === addressed) history.back();
    else {
      opened.current = addressed;
      rename(at());
    }
  };

  return (
    <div ref={page} class={one ? "f-agentpage one" : "f-agentpage"}>
      <PageHead title="Agents" line={countLine(rows)} />
      <div class="f-asks">
        {agentsError.value && <Notice tone="bad">The agents were not read: {agentsError.value}</Notice>}
        <LostDrafts of={(a) => ours(askProject(a))} />
      </div>
      {!all && !agentsError.value && <p class="f-muted">Loading</p>}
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
              text={texts[chosen.pane] ?? ""}
              onText={(t) => setTexts((was) => ({ ...was, [chosen.pane]: t }))}
            />
          </div>
        </div>
      )}
    </div>
  );
}
