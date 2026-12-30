import { create } from "@bufbuild/protobuf";
import { signal } from "@preact/signals";
import { useState } from "preact/hooks";

import { type KnownProject, KnownProjectSchema } from "../../../gen/f10/v1/projects_pb";
import { Count } from "../kit/Count";
import { Icon } from "../kit/Icon";
import { Popover } from "../kit/Popover";
import { SearchField } from "../kit/SearchField";
import { writeAddress } from "../places";
import { askProject, calledOf, listedAs, nameOf, openAsks, project, projectAt, projects, projectsRead } from "../store";
import { leave } from "../unsent";
import "../task/mover.css";
import { switchPlace } from "./pages";
import "./projectswitcher.css";
import { TypedProject } from "./TypedProject";

/** switcherOpen is whether the panel is open, which the P key sets too. */
export const switcherOpen = signal(false);

/** Past this many projects the panel has a search. */
const FEW = 7;

/** plain says a click opens the link here, not in another tab or window. */
const plain = (e: MouseEvent) => !(e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) && e.button === 0;

function Row({ p, current, asks }: { p: KnownProject; current: boolean; asks: number }) {
  const to = writeAddress(p.slug, switchPlace());
  return (
    <li>
      <a
        href={to}
        aria-current={current ? "true" : undefined}
        onClick={(e) => {
          if (!plain(e)) return;
          e.preventDefault();
          switcherOpen.value = false;
          if (!current && to) leave(to);
        }}
      >
        <span class="tick">{current && <Icon name="check" />}</span>
        <span class="what">
          <b>{calledOf(p)}</b>
          <small>{projects.value.some((x) => x !== p && x.id === p.id) ? p.checkout : p.id}</small>
        </span>
        <Count n={asks} label="waiting for your answer" you />
      </a>
    </li>
  );
}

/** rowsOf is the panel's projects. One opened by its path, which the daemon does not watch, has a row too. */
function rowsOf(): KnownProject[] {
  const open = project.value;
  if (!open || listedAs(open)) return projects.value;
  return [projectAt(open) ?? create(KnownProjectSchema, { id: open, name: nameOf(open), checkout: open }), ...projects.value];
}

/** Whether a project is typed, because none could be listed. */
const typing = () => projects.value.length === 0 && projectsRead.value !== "loading";

/** canSwitch says there is another project to go to. */
export function canSwitch(): boolean {
  return typing() || rowsOf().length > 1;
}

/** ProjectSwitcher is the project the whole tab is about. With no other to go to it is only the name. */
export function ProjectSwitcher() {
  const [query, setQuery] = useState("");
  const open = project.value;
  const listed = listedAs(open);
  const all = rowsOf();
  const name = open && nameOf(open);
  if (!canSwitch()) return <b class="f-project">{name}</b>;

  // by checkout, because two owners may each have a project of one name
  const waiting = new Map<string, number>();
  for (const a of openAsks.value ?? []) {
    const at = listedAs(askProject(a))?.checkout;
    if (at) waiting.set(at, (waiting.get(at) ?? 0) + 1);
  }
  const elsewhere = [...waiting.keys()].some((at) => at !== listed?.checkout);
  const q = query.trim().toLowerCase();
  const shown = all.filter((p) => !q || `${p.id} ${p.slug}`.toLowerCase().includes(q));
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
            <Row key={p.checkout} p={p} current={p.checkout === open} asks={waiting.get(p.checkout) ?? 0} />
          ))}
        </ul>
      )}
      {q && shown.length === 0 && <p>No project matches.</p>}
      {typing() ? <TypedProject /> : <p>A yellow number is agents waiting for your answer.</p>}
    </Popover>
  );
}
