import { Mark } from "../task/Mover";
import "../task/tasklist.css";
import "./agentlist.css";
import type { AgentRow, StateGroup } from "./rows";
import { nowOf, titleOf } from "./words";

/** AgentList is a project's agents by what they do. Picking one shows it in the AgentPanel. */
export function AgentList(props: { groups: StateGroup[]; chosen: string; onChoose: (pane: string) => void }) {
  const { groups, chosen, onChoose } = props;
  // two main sessions of one checkout differ by their agent's name alone
  const mains = groups.flatMap((g) => g.rows).filter((r) => r.main);
  const twin = (r: AgentRow) => r.main && mains.some((m) => m !== r && m.root === r.root);
  return (
    <div class="f-groups">
      {groups.map((g) => (
        <section key={g.title} class="f-group" aria-label={g.title}>
          <h3>
            {g.side && <Mark side={g.side} />}
            {g.title} <span class="n">{g.rows.length}</span>
          </h3>
          {g.rows.map((r) => (
            <button
              key={r.pane}
              type="button"
              class="f-pick"
              data-pane={r.pane}
              aria-pressed={r.pane === chosen}
              onClick={() => onChoose(r.pane)}
            >
              <span class="f-id">{r.task || (r.main ? "main" : "")}</span>
              <span class="what">
                {/* the id is beside it already */}
                {titleOf(r) && <b>{titleOf(r)}</b>}
                <small>{[twin(r) && r.name, nowOf(r)].filter(Boolean).join(": ")}</small>
              </span>
            </button>
          ))}
        </section>
      ))}
    </div>
  );
}
