import { useEffect, useState } from "preact/hooks";

import { DayTaskState, type ListDaysResponse, type ProjectDay, type ProjectLink } from "../../../gen/f10/v1/day_pb";
import { message } from "../api";
import { ago } from "../format";
import { href, navigate } from "../router";
import { api, boardChanged, dayChanged, openAsks } from "../store";
import { Section, TaskLink } from "./common";
import { remember, Timeline } from "./Day";

/** The picker's value while the address names more than one group. */
const SEVERAL = "\u0000several";

/** progress is how much of a Day is done, such as "3 of 5 done", "" for a Day with no tasks. */
export function progress(p: ProjectDay): string {
  const tasks = p.day?.tasks ?? [];
  if (tasks.length === 0) return "";
  const done = tasks.filter((t) => t.state === DayTaskState.FINISHED).length;
  return `${done} of ${tasks.length} done`;
}

/**
 * checked says how old a project's last host read is, since this page asks
 * no host and its count would otherwise look current. It is "" for a Day
 * with no unfinished request, which no read could change.
 */
export function checked(p: ProjectDay, now = Date.now()): string {
  const d = p.day;
  const open = d?.tasks.some((t) => t.pr && t.state !== DayTaskState.FINISHED && t.state !== DayTaskState.CLOSED);
  if (!d || !open) return "";
  if (d.checkError) return `check failed: ${d.checkError}`;
  return d.checkedAt ? `checked ${ago(d.checkedAt, now)}` : "not checked";
}

/** linkLines is a project's links to the other projects on the page, a phrase each. */
export function linkLines(p: ProjectDay, links: ProjectLink[], names: Map<string, string>): string[] {
  return links
    .filter((l) => l.from === p.id && names.has(l.to))
    .map((l) => {
      const to = names.get(l.to);
      if (l.relation === "depends") return `uses ${to}`;
      if (l.relation === "dev") return `uses ${to} (dev)`;
      return `${l.relation} ${to}`;
    });
}

export function ProjectRow(props: { project: ProjectDay; links: ProjectLink[]; names: Map<string, string>; now?: number }) {
  const { project: p, links, names } = props;
  const d = p.day;
  const at = p.checkout;
  const dayHref = href("/day", { p: at });
  const next = d?.tasks.find((t) => t.task?.id === d.next)?.task;
  const moved = d?.moved ?? [];
  const fresh = checked(p, props.now);
  const lines = linkLines(p, links, names);
  return (
    <div class="card me-row" data-project={p.id}>
      <div class="run-head">
        {p.error ? <strong>{p.name}</strong> : <a class="me-name" href={href("/project", { p: at })}>{p.name}</a>}
        {p.role && <span class="muted small">{p.role}</span>}
        {p.asks.length > 0 && (
          <a class="tag me-asks" href="/inbox" title={p.asks.map((a) => `${a.task}: ${a.text}`).join("\n")}>
            {p.asks.length === 1 ? `${p.asks[0].task || "an agent"} waits for an answer` : `${p.asks.length} agents wait for an answer`}
          </a>
        )}
        <span class="muted small">{progress(p)}</span>
        {fresh &&
          (p.error ? (
            <span class="muted small me-checked">{fresh}</span>
          ) : (
            <a class="muted small me-checked" href={dayHref}>
              {fresh}
            </a>
          ))}
      </div>
      {p.error && <p class="error small">{p.error}</p>}
      {d && !p.error && <Timeline day={d} compact={dayHref} />}
      {next && (
        <p class="small me-next">
          <span class="muted">next </span>
          <TaskLink task={next} project={at} />
        </p>
      )}
      {moved.length > 0 && (
        <details class="done-fold me-moved">
          <summary>
            {moved.length} moved to {[...new Set(moved.map((m) => m.to))].join(", ")}
          </summary>
          <ul class="list">
            {moved.map((m) => (
              <li key={m.task?.id}>
                {m.task && <TaskLink task={m.task} project={at} />}
                {m.reason && <span class="muted small"> {m.reason}</span>}
              </li>
            ))}
          </ul>
        </details>
      )}
      {lines.length > 0 && <p class="muted small me-links">{lines.join(" · ")}</p>}
    </div>
  );
}

/** Me is every project's Day on one page, read from saved data: a row each, and a click opens the project. */
export function Me(props: { groups: string[] }) {
  const [res, setRes] = useState<ListDaysResponse | null>(null);
  const [error, setError] = useState("");
  const key = props.groups.join("\n");

  useEffect(() => {
    let gone = false;
    const read = async () => {
      try {
        const r = await api.day.listDays({ groups: props.groups });
        if (gone) return;
        for (const p of r.projects) if (p.day) remember(p.checkout, p.day);
        setRes(r);
        setError("");
      } catch (e) {
        if (!gone) setError(message(e));
      }
    };
    void read();
    // the store debounces these, so a burst of rows is one read
    let first = true;
    const again = () => {
      if (!first) void read();
    };
    const stops = [dayChanged.subscribe(again), boardChanged.subscribe(again), openAsks.subscribe(again)];
    first = false;
    return () => {
      gone = true;
      for (const stop of stops) stop();
    };
  }, [key]);

  const names = new Map((res?.projects ?? []).map((p) => [p.id, p.name]));
  // the picker names one group: an address that names several keeps them
  // all, and says so, until the person picks
  const several = props.groups.length > 1;
  const group = several ? SEVERAL : (props.groups[0] ?? "");
  // a group the address names stays pickable when the config no longer declares it
  const groups = [...new Set([...(res?.groups ?? []), ...props.groups])];

  return (
    <Section title="My day">
      {groups.length > 0 && (
        <div class="card form">
          <label>
            Group
            <select value={group} onChange={(e) => navigate(href("/me", { g: (e.target as HTMLSelectElement).value }))}>
              <option value="">Every project</option>
              {several && (
                <option value={SEVERAL} disabled>
                  {props.groups.join(", ")}
                </option>
              )}
              {groups.map((g) => (
                <option key={g} value={g}>
                  {g}
                </option>
              ))}
            </select>
          </label>
        </div>
      )}
      {error && <p class="error">{error}</p>}
      {!res && !error && <p class="muted">Loading…</p>}
      {res && (
        <p class="muted small">
          {res.date} · saved data only, no host is asked from this page
        </p>
      )}
      {res?.notes.map((n) => (
        <p key={n} class="muted small me-note">
          {n}
        </p>
      ))}
      {res && res.projects.length === 0 && (
        <p class="muted">No project has a Day for today, and no agent waits for an answer. A project's Day tab is where its Day is made.</p>
      )}
      <div class="table">
        {res?.projects.map((p) => <ProjectRow key={p.id} project={p} links={res.links} names={names} />)}
      </div>
    </Section>
  );
}
