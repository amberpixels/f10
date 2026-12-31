import type { SettingEntry, Settings } from "../../../gen/f10/v1/projects_pb";
import { Fold } from "../kit/Fold";
import { CopyKey } from "../task/CopyKey";
import { FlowSteps } from "./FlowSteps";
import { baseName, drawn, isSet, originWords, underKey, writtenOf } from "./model";
import { PaceCard } from "./PaceCard";
import { Value, ValueRows } from "./ValueRows";

/** Files is where the settings are kept, for whoever changes one by hand. */
function Files({ s }: { s: Settings }) {
  const files = [
    ...s.layers.filter((l) => l.file).map((l) => ({ path: l.file, about: l.label === "main" || !l.label ? "This project's" : `This project's, ${l.label}`, exists: true })),
    ...s.machine.map((f) => ({ path: f.path || f.name, about: f.about, exists: f.exists })),
  ];
  return (
    <section class="f-setgroup" aria-label="Settings files">
      <h3>Settings files</h3>
      <p class="f-muted">The settings are kept here. A change by hand shows up on this page.</p>
      <ul class="f-setfiles">
        {files.map((f) => (
          <li key={f.path} data-file={baseName(f.path)}>
            <code>{f.path}</code>
            {s.whole && <CopyKey text={f.path} label={`Copy the path of ${baseName(f.path)}`} />}
            <span class="f-muted">
              {f.about}
              {!f.exists && ". Nobody has written it"}
            </span>
          </li>
        ))}
      </ul>
    </section>
  );
}

/** Unruled counts the settings with no control, and names those somebody set. */
function Unruled({ s, entries }: { s: Settings; entries: SettingEntry[] }) {
  const set = entries.map((e) => ({ e, rows: writtenOf(s, e) })).filter(({ e, rows }) => rows.length > 0 || (isSet(e) && (e.person || e.origin?.layer !== "user")));
  return (
    <section class="f-setgroup" aria-label="Changed by hand">
      <h3>Changed by hand</h3>
      <p class="f-muted" data-count={entries.length}>
        {entries.length} settings have no control here yet. {set.length === 0 ? "None of them is set." : `${set.length} ${set.length === 1 ? "is" : "are"} set, in the file each one names.`}
      </p>
      {set.length > 0 && (
        <ul class="f-setvalues">
          {set.map(({ e, rows }) => {
            // the lists of f10 config word a value for a person, and a drawn one is under its own title
            const row = rows[0];
            return (
              <li key={`${e.person} ${e.name}`} data-byhand={e.name}>
                <div class="name">
                  <strong>{e.label}</strong>
                  <p>{e.about}.</p>
                </div>
                <div class="what">
                  {drawn(e) ? (
                    <span class="f-muted">Shown below</span>
                  ) : rows.length > 1 ? (
                    rows.map((r) => (
                      <div key={r.key}>
                        <code>{r.key}</code> <Value s={r} />
                      </div>
                    ))
                  ) : (
                    <Value s={row ?? e} />
                  )}
                </div>
                <span class="origin">{originWords((row ?? e).origin)}</span>
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
}

/** Pictures is what has an editor of its own to come, shown as f10 config has it. */
function Pictures({ s }: { s: Settings }) {
  const flows = s.project.find((x) => x.key === "flows");
  const list = (title: string, about: string, key: string) => {
    const rows = [...underKey(s.project, key), ...s.machine.flatMap((f) => underKey(f.settings, key))];
    return (
      rows.length > 0 && (
        <section class="f-setgroup" aria-label={title}>
          <h3>{title}</h3>
          <p class="f-muted">{about}</p>
          <ValueRows rows={rows} />
        </section>
      )
    );
  };
  return (
    <>
      {flows && (
        <section class="f-setgroup" aria-label="Flows">
          <h3>Flows</h3>
          <p class="f-muted">
            {flows.about}. From {originWords(flows.origin)}.
          </p>
          {flows.withheld && <Value s={flows} />}
          {s.flows.map((f) => (
            <FlowSteps key={f.name} flow={f} />
          ))}
        </section>
      )}
      {s.paces.length > 0 && (
        <section class="f-setgroup" aria-label="Speeds">
          <h3>Speeds</h3>
          <p class="f-muted">What each one changes in the flow it runs.</p>
          <div class="f-setpaces">
            {s.paces.map((p) => (
              <PaceCard key={p.name} pace={p} />
            ))}
          </div>
        </section>
      )}
      {list("Limits", "The most any speed may do here.", "ceiling")}
      {list("Models", "The agent, model and effort each step runs on.", "agents")}
      {list("Servers", "What the project runs while a task is worked on.", "services")}
    </>
  );
}

/** Advanced is what the page only shows: the files, what has no control yet, and the project's own words. */
export function Advanced({ s, entries }: { s: Settings; entries: SettingEntry[] }) {
  // a heading nobody wrote has nothing to say
  const words = s.sections.filter((x) => x.value || x.withheld);
  return (
    <>
      <Files s={s} />
      <Unruled s={s} entries={entries} />
      <Pictures s={s} />
      {words.length > 0 && (
        <Fold summary={`What project.md says in words (${words.length})`}>
          <ValueRows rows={words} />
        </Fold>
      )}
    </>
  );
}
