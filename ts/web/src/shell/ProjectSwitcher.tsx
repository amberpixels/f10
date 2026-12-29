import { signal } from "@preact/signals";
import { useState } from "preact/hooks";

import type { KnownProject } from "../../../gen/f10/v1/projects_pb";
import { projectLabel } from "../format";
import { Count } from "../kit/Count";
import { Icon } from "../kit/Icon";
import { Popover } from "../kit/Popover";
import { SearchField } from "../kit/SearchField";
import { askProject, listedAs, openAsks, project, projects, projectsRead } from "../store";
import { leave } from "../unsent";
import "../task/mover.css";
import { switchHref } from "./pages";
import "./projectswitcher.css";
import { TypedProject } from "./TypedProject";

/** switcherOpen is whether the panel is open, which the P key sets too. */
export const switcherOpen = signal(false);

/** Past this many projects the panel has a search. */
const FEW = 7;

/** plain says a click opens the link here, not in another tab or window. */
const plain = (e: MouseEvent) => !(e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) && e.button === 0;

function Row({ p, current, asks }: { p: Pick<KnownProject, "id" | "name">; current: boolean; asks: number }) {
  const to = switchHref(p.id);
  return (
    <li>
      <a
        href={to}
        aria-current={current ? "true" : undefined}
        onClick={(e) => {
          if (!plain(e)) return;
          e.preventDefault();
          switcherOpen.value = false;
          if (!current) leave(to);
        }}
      >
        <span class="tick">{current && <Icon name="check" />}</span>
        <span class="what">
          <b>{p.name}</b>
          <small>{p.id}</small>
        </span>
        <Count n={asks} label="waiting for your answer" you />
      </a>
    </li>
  );
}

/** ProjectSwitcher is the project the whole tab is about. With no other to go to it is only the name. */
export function ProjectSwitcher() {
  const [query, setQuery] = useState("");
  const open = project.value;
  const listed = listedAs(open);
  // one opened by its path, which the daemon does not watch, has a row too
  const all = open && !listed ? [{ id: open, name: projectLabel(open) }, ...projects.value] : projects.value;
  const name = listed?.name ?? projectLabel(open);
  const typed = projects.value.length === 0 && projectsRead.value !== "loading";
  if (!typed && all.length < 2) return <b class="f-project">{name}</b>;

  // by id, because two owners may each have a project of one name
  const waiting = new Map<string, number>();
  for (const a of openAsks.value ?? []) {
    const id = listedAs(askProject(a))?.id;
    if (id) waiting.set(id, (waiting.get(id) ?? 0) + 1);
  }
  const elsewhere = [...waiting.keys()].some((id) => id !== listed?.id);
  const q = query.trim().toLowerCase();
  const shown = all.filter((p) => !q || p.id.toLowerCase().includes(q));
  return (
    <Popover
      label="Projects"
      class="f-projects"
      placement="bottom-start"
      open={switcherOpen.value}
      onOpenChange={(on) => {
        switcherOpen.value = on;
        if (!on) setQuery("");
      }}
      trigger={(props) => (
        <button
          type="button"
          {...props}
          class="f-switch"
          aria-label={`Project: ${name || "none"}. Switch project${elsewhere ? ". Another project needs you" : ""}`}
        >
          <b>{name || "Pick a project"}</b>
          <Icon name="down" size={14} />
          {elsewhere && <span class="f-mark f-you" title="Another project needs you" />}
        </button>
      )}
    >
      {all.length > FEW && <SearchField label="Find a project" value={query} onInput={setQuery} />}
      {all.length > 0 && (
        <ul>
          {shown.map((p) => (
            <Row key={p.id} p={p} current={p.id === (listed?.id ?? open)} asks={waiting.get(p.id) ?? 0} />
          ))}
        </ul>
      )}
      {q && shown.length === 0 && <p>No project matches.</p>}
      {typed ? <TypedProject /> : <p>A yellow number is agents waiting for your answer.</p>}
    </Popover>
  );
}
