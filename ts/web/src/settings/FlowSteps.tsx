import type { SettingsFlow } from "../../../gen/f10/v1/projects_pb";
import { Icon } from "../kit/Icon";
import "./settings.css";

/** FlowSteps is a flow as it is written: its steps in order, each with its argument. */
export function FlowSteps({ flow }: { flow: SettingsFlow }) {
  return (
    <section class="f-flowsteps" data-flow={flow.name}>
      <h4>{flow.name}</h4>
      <ol aria-label={`Steps of ${flow.name}`}>
        {flow.steps.map((entry, i) => {
          const at = entry.indexOf(":");
          return (
            <li key={i}>
              {i > 0 && <Icon name="right" size={14} class="f-muted" />}
              <span>{at < 0 ? entry : entry.slice(0, at)}</span>
              {at >= 0 && <small>{entry.slice(at + 1)}</small>}
            </li>
          );
        })}
      </ol>
    </section>
  );
}
