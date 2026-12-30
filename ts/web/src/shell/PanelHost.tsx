import { useRef } from "preact/hooks";

import { projectLabel } from "../format";
import { SidePanel } from "../kit/SidePanel";
import { onLink } from "../router";
import { listedAs, project } from "../store";
import { PanelQuestion } from "./Leaving";
import { NewTask } from "./NewTask";
import { askClose, panel } from "./panels";
import "./panels.css";
import { RunAudit } from "./RunAudit";
import { StartTasks } from "./StartTasks";

const HEADS = {
  new: { title: "New task", lead: "It goes to the project's tracker." },
  start: { title: "Start tasks", lead: "Each task gets its own worktree and its own agent." },
  audit: { title: "Run an audit", lead: "An agent of its own reads how the work of a window fits together." },
};

/** PanelHost is what opens over any page. It stays mounted, so that closing gives the focus back. */
export function PanelHost() {
  const open = panel.value;
  const last = useRef(open || "new");
  if (open) last.current = open;
  const head = HEADS[last.current];
  const proj = project.value;
  return (
    <SidePanel title={head.title} lead={`In ${listedAs(proj)?.name ?? projectLabel(proj)}. ${head.lead}`} open={!!open} onClose={askClose}>
      {/* the panel is drawn outside the frame, whose own handler keeps links in the app */}
      <div class="f-panel-body" onClick={onLink}>
        <PanelQuestion />
        {open === "new" && <NewTask project={proj} />}
        {open === "start" && <StartTasks project={proj} />}
        {open === "audit" && <RunAudit project={proj} />}
      </div>
    </SidePanel>
  );
}
