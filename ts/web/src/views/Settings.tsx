import { useEffect, useState } from "preact/hooks";

import type { Setting, Settings, SettingsFile, SettingsProblem } from "../../../gen/f10/v1/projects_pb";
import { message } from "../api";
import { projectLabel } from "../format";
import { Fold } from "../kit/Fold";
import { Notice } from "../kit/Notice";
import { Segmented } from "../kit/Segmented";
import { href, rename, route } from "../router";
import { FlowSteps } from "../settings/FlowSteps";
import { baseName, ceilingOf, countLine, groupsOf, isSet, named, originWords, problemsOf } from "../settings/model";
import { PaceCard } from "../settings/PaceCard";
import { ELSEWHERE, SettingRows, Value } from "../settings/SettingRow";
import { PageFrame } from "../shell/PageFrame";
import { api, keepProject } from "../store";
import { CopyKey } from "../task/CopyKey";
import { ExternalLink } from "../task/links";

const DOCS = "https://github.com/amberpixels/f10/blob/main/docs/project-setup.md";

/** Where is a file to edit, with its path to copy. */
function Where({ path, missing }: { path: string; missing?: boolean }) {
  return (
    <p class="f-setpath">
      {missing ? "Write it as" : "Change it in"} <code>{path}</code>
      <CopyKey text={path} label={`Copy the path of ${baseName(path)}`} />
    </p>
  );
}

function Problem({ p }: { p: SettingsProblem }) {
  return (
    <Notice tone={p.error ? "bad" : "warn"}>
      {p.message || `${baseName(p.file) || "The setup"} has a problem. What it says is shown only on the computer f10 runs on.`}
    </Notice>
  );
}

/** Written says where the project's settings are, for whoever wants to change one. */
function Written({ s }: { s: Settings }) {
  const files = s.layers.filter((l) => l.file);
  if (files.length === 0) return <p class="f-muted">This project has no project.md, so every setting is a default or yours for every project.</p>;
  if (!s.whole) return <p class="f-muted">They are changed in {files.map((l) => l.file).join(", ")}, on the computer f10 runs on.</p>;
  return (
    <>
      {files.map((l) => (
        <Where key={l.file} path={l.file} />
      ))}
    </>
  );
}

function Flows({ s, onlySet }: { s: Settings; onlySet: boolean }) {
  const flows = named(s, "flows");
  if (!flows || (onlySet && !isSet(flows))) return null;
  return (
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
  );
}

function Paces({ s, onlySet }: { s: Settings; onlySet: boolean }) {
  const paces = onlySet
    ? s.paces.map((p) => ({ ...p, changes: p.changes.filter(isSet) })).filter((p) => p.changes.length > 0)
    : s.paces;
  const pace = named(s, "pace");
  const own: Setting[] = [...(pace ? [pace] : []), ...ceilingOf(s)].filter((x) => !onlySet || isSet(x));
  if (paces.length + own.length === 0) return null;
  return (
    <section class="f-setgroup" aria-label="Paces">
      <h3>Paces</h3>
      <p class="f-muted">What each pace changes in the flow it runs.</p>
      <div class="f-paces">
        {paces.map((p) => (
          <PaceCard key={p.name} pace={p} />
        ))}
      </div>
      {own.length > 0 && <SettingRows rows={own} />}
    </section>
  );
}

function Project({ s, project, onlySet }: { s: Settings; project: string; onlySet: boolean }) {
  // a heading nobody wrote has nothing to say
  const sections = s.sections.filter((x) => (onlySet ? isSet(x) : x.value || x.withheld));
  const groups = groupsOf(s, onlySet);
  return (
    <section class="f-setpart" aria-label="This project">
      <h2>This project: {projectLabel(project)}</h2>
      <Written s={s} />
      <Flows s={s} onlySet={onlySet} />
      <Paces s={s} onlySet={onlySet} />
      {groups.map((g) => (
        <section key={g.name} class="f-setgroup" aria-label={g.name}>
          <h3>{g.name}</h3>
          <SettingRows rows={g.rows} />
        </section>
      ))}
      {sections.length > 0 && (
        <Fold summary={`What project.md says in words (${sections.length})`}>
          <SettingRows rows={sections} />
        </Fold>
      )}
    </section>
  );
}

function File({ f, whole, onlySet }: { f: SettingsFile; whole: boolean; onlySet: boolean }) {
  const rows = onlySet ? f.settings.filter(isSet) : f.settings;
  if (onlySet && rows.length + f.problems.length === 0) return null;
  return (
    <section class="f-setgroup" data-file={f.name} aria-label={f.name}>
      <h3>{f.name}</h3>
      <p class="f-muted">
        {f.about}.{!f.exists && " Nobody has written it."}
      </p>
      {f.command ? (
        <p class="f-setpath">
          Change it with <code>{f.command}</code>
          <CopyKey text={f.command} label="Copy the command" />
        </p>
      ) : (
        whole && <Where path={f.path} missing={!f.exists} />
      )}
      {f.problems.length > 0 && <p>It has a problem, shown at the top of the page.</p>}
      {rows.length > 0 && <SettingRows rows={rows} />}
    </section>
  );
}

/** SettingsBody is the page under its head. */
export function SettingsBody({ s, project, onlySet }: { s: Settings; project: string; onlySet: boolean }) {
  return (
    <>
      {problemsOf(s).map((p, i) => (
        <Problem key={i} p={p} />
      ))}
      {!s.whole && <p class="f-muted">Commands, people, paths and free text say "{ELSEWHERE}".</p>}
      <Project s={s} project={project} onlySet={onlySet} />
      <section class="f-setpart" aria-label="This machine">
        <h2>This machine, for every project</h2>
        {s.machine.map((f) => (
          <File key={f.name} f={f} whole={s.whole} onlySet={onlySet} />
        ))}
      </section>
      <p class="f-muted">
        A setting nobody set and that has no default is not listed.{" "}
        <ExternalLink href={DOCS} icon="github" name="Every key" />
      </p>
    </>
  );
}

const ALL = "All";
const SET = "Set in a file";

/** SettingsView is what the project and this machine are set to. It reads the files when it opens, and writes none. */
export function SettingsView({ project }: { project: string }) {
  const [s, setS] = useState<Settings | null>(null);
  const [error, setError] = useState("");
  const onlySet = route.value.q.get("set") === "1";

  useEffect(() => {
    if (!project.trim()) return;
    let gone = false;
    api.projects.getSettings({ project }).then(
      (res) => {
        if (gone) return;
        setS(res.settings ?? null);
        setError("");
        keepProject(project);
      },
      (e) => !gone && setError(message(e)),
    );
    return () => {
      gone = true;
    };
  }, [project]);

  const show = (v: string) => rename(href("/settings", { p: project, set: v === SET ? "1" : "" }));
  return (
    <PageFrame
      title="Settings"
      lead={s && countLine(s)}
      end={<Segmented label="Which settings" options={[ALL, SET]} value={onlySet ? SET : ALL} onChange={show} />}
    >
      {error && <Notice tone="bad">The settings were not read: {error}</Notice>}
      {!s && !error && <p class="f-muted">Loading</p>}
      {s && <SettingsBody s={s} project={project} onlySet={onlySet} />}
    </PageFrame>
  );
}
