import { useEffect, useLayoutEffect, useMemo, useRef } from "preact/hooks";

import type { SettingEntry, Settings, SettingsProblem } from "../../../gen/f10/v1/projects_pb";
import { EmptyState } from "../kit/EmptyState";
import { KeyLink } from "../kit/Button";
import { Icon } from "../kit/Icon";
import { Notice } from "../kit/Notice";
import { Skeleton } from "../kit/Skeleton";
import { rename, route } from "../router";
import { Advanced } from "../settings/Advanced";
import { EntryRow } from "../settings/Control";
import { Forms } from "../settings/draft";
import { hasEditor } from "../settings/editor";
import { Editor } from "../settings/Editors";
import { baseName, found, problemsOf, writtenOf } from "../settings/model";
import { idOf, Saving } from "../settings/saving";
import { SectionNav } from "../settings/SectionNav";
import { ADVANCED, type Section, sectionOf, sectionsOf } from "../settings/sections";
import { SettingList } from "../settings/SettingList";
import { ELSEWHERE, ValueRows } from "../settings/ValueRows";
import { onPhone } from "../shell/full";
import { useFind } from "../shell/keys";
import { PageFrame } from "../shell/PageFrame";
import { api, hrefTo, keepProject, nameOf, settingsChanged } from "../store";
import { ExternalLink } from "../task/links";
import { useUnsent } from "../unsent";

const DOCS = "https://github.com/amberpixels/f10/blob/main/docs/project-setup.md";

function Problem({ p }: { p: SettingsProblem }) {
  return (
    <Notice tone={p.error ? "bad" : "warn"}>
      {p.message || `${baseName(p.file) || "The setup"} has a problem. What it says is shown only on the computer f10 runs on.`}
    </Notice>
  );
}

/** Rows is entries with a control, those of one title together. */
function Rows({ s, entries, saving, title }: { s: Settings; entries: SettingEntry[]; saving: Saving; title?: string }) {
  const parts = [...new Set(entries.map((e) => e.part))].sort((a, b) => Number(!!a) - Number(!!b));
  return (
    <>
      {parts.map((part) => (
        <SettingList key={part} title={[title, part].filter(Boolean).join(": ") || undefined}>
          {entries
            .filter((e) => e.part === part)
            .map((e) => (
              <EntryRow key={idOf(e)} s={s} e={e} saving={saving} />
            ))}
        </SettingList>
      ))}
    </>
  );
}

/** Reasons says once why some of what is shown cannot be changed. */
function Reasons({ entries }: { entries: SettingEntry[] }) {
  const why = new Set(entries.filter((e) => !e.changeable && (!e.noControl || hasEditor(e))).map((e) => e.whyNot));
  return (
    <>
      {[...why].map((w) => (
        <Notice key={w} tone="warn">
          {w[0]?.toUpperCase() + w.slice(1)}
        </Notice>
      ))}
    </>
  );
}

function Found({ s, sections, saving, query, href }: { s: Settings; sections: Section[]; saving: Saving; query: string; href: (slug: string) => string }) {
  const hits = s.entries.filter((e) => found(e, query));
  const count = `${hits.length} ${hits.length === 1 ? "setting" : "settings"} for "${query}"`;
  return (
    <>
      <header>
        <h2>{count}</h2>
        <p class="f-sr" role="status">
          {count}
        </p>
      </header>
      {hits.length === 0 && (
        <EmptyState title="No setting says that">
          <p>Try a word of what it does, such as merge.</p>
        </EmptyState>
      )}
      {s.whole && <Reasons entries={hits} />}
      {sections.map((sec) => {
        const here = hits.filter((e) => sectionOf(e).slug === sec.slug);
        if (here.length === 0) return null;
        const plain = here.filter((e) => !e.noControl);
        const formed = here.filter(hasEditor);
        const byHand = here.filter((e) => e.noControl && !hasEditor(e));
        return (
          <div key={sec.slug} class="f-setgroup" data-found={sec.slug}>
            {plain.length > 0 && <Rows s={s} entries={plain} saving={saving} title={sec.group} />}
            {formed.length > 0 && (
              <SettingList title={plain.length ? undefined : sec.group}>
                {formed.map((e) => (
                  <li key={idOf(e)} class="f-set" data-formed={idOf(e)}>
                    <div class="what">
                      <b>{e.label}</b>
                      <span>{e.about}.</span>
                    </div>
                    <div class="ctl">
                      <KeyLink href={href(sec.slug)}>Open {sec.group}</KeyLink>
                    </div>
                  </li>
                ))}
              </SettingList>
            )}
            {byHand.length > 0 && (
              <SettingList title={plain.length ? undefined : sec.group} about="These have no control here yet. They are changed in their file.">
                {byHand.map((e) => (
                  <li key={idOf(e)} class="f-set stack" data-byhand={e.name}>
                    <div class="what">
                      <b>{e.label}</b>
                      <span>{e.about}.</span>
                    </div>
                    <div class="ctl">{writtenOf(s, e).length > 0 ? <ValueRows rows={writtenOf(s, e)} /> : <span class="f-muted">Not set{e.writes && `. Its file is ${e.writes}`}</span>}</div>
                  </li>
                ))}
              </SettingList>
            )}
          </div>
        );
      })}
    </>
  );
}

/** SettingsBody is the page under its head. */
function SettingsBody({ s, project, section, saving, forms }: { s: Settings; project: string; section: string; saving: Saving; forms: Forms }) {
  const query = route.value.q.get("q") ?? "";
  const find = useRef<HTMLInputElement>(null);
  const title = useRef<HTMLHeadingElement>(null);
  useFind(() => find.current);

  const sections = sectionsOf(s.entries);
  const at = sections.find((x) => x.slug === section) ?? sections[0];
  const problems = problemsOf(s);
  const href = (slug: string) => hrefTo(project, { page: "settings", section: slug }) ?? "/";
  const wrong = new Set(s.entries.filter((e) => saving.wrong(idOf(e))).map((e) => sectionOf(e).slug));
  const item = (x: Section) => ({ name: x.group, href: href(x.slug), active: !query && x.slug === at.slug, problem: wrong.has(x.slug) || (x.slug === ADVANCED && problems.some((p) => p.error)) });

  // on a phone the link that was pressed goes with the list
  const was = useRef(section);
  useLayoutEffect(() => {
    if (section && section !== was.current && onPhone()) title.current?.focus();
    was.current = section;
  }, [section]);

  const here = s.entries.filter((e) => sectionOf(e).slug === at.slug);
  const show = (q: string) => rename(hrefTo(project, { page: "settings", section: section || undefined }, { q }) ?? "/");
  return (
    <>
      {problems.map((p, i) => (
        <Problem key={i} p={p} />
      ))}
      {!s.whole && (
        <Notice>
          Settings are changed only on the computer f10 runs on. People, paths, free text and most commands say "{ELSEWHERE}".
        </Notice>
      )}
      <div class="f-settings" data-open={section || undefined} data-finding={query ? "" : undefined}>
        <SectionNav
          groups={[
            { name: nameOf(project), items: sections.filter((x) => !x.person).map(item) },
            { name: "You, in every project", items: sections.filter((x) => x.person).map(item) },
          ]}
          find={query}
          onFind={show}
          findRef={find}
        />
        <div class="body">
          {query.trim() ? (
            <Found s={s} sections={sections} saving={saving} query={query.trim()} href={href} />
          ) : (
            <section class="f-setgroup" aria-labelledby="settings-section" data-section={at.slug}>
              <header>
                <a class="f-setback" href={hrefTo(project, { page: "settings" }) ?? "/"}>
                  <Icon name="left" size={14} /> All settings
                </a>
                <h2 id="settings-section" ref={title} tabIndex={-1}>
                  {at.group}
                </h2>
                {at.lead && <p class="f-muted">{at.lead}</p>}
              </header>
              {s.whole && <Reasons entries={here} />}
              {here.filter(hasEditor).map((e) => (
                <Editor key={idOf(e)} s={s} e={e} forms={forms} />
              ))}
              <Rows s={s} entries={here.filter((e) => !e.noControl)} saving={saving} />
              {at.slug === ADVANCED && (
                <>
                  <Advanced s={s} entries={here.filter((e) => e.noControl && !hasEditor(e))} />
                  <p class="f-muted">
                    What each one takes: <ExternalLink href={DOCS} icon="github" name="Every key" />
                  </p>
                </>
              )}
            </section>
          )}
        </div>
      </div>
      <p class="f-sr" role="status" data-said>
        {saving.said.value}
      </p>
    </>
  );
}

/** SettingsView is what the project and the person are set to, each setting with its control. */
export function SettingsView({ project, section = "" }: { project: string; section?: string }) {
  const saving = useMemo(
    () =>
      new Saving({
        read: async () => (await api.projects.getSettings({ project })).settings,
        change: (c) => api.projects.changeSetting({ project, ...c }),
      }),
    [project],
  );
  const forms = useMemo(() => new Forms(saving, (c) => api.projects.checkSetting({ project, ...c })), [saving]);
  const s = saving.settings.value;
  const error = saving.error.value;
  const changed = settingsChanged.value;
  // the rows are read below, by what draws them
  void saving.rows.value;

  useEffect(() => {
    if (!project.trim()) return;
    void saving.read().then(() => saving.settings.peek() && !saving.error.peek() && keepProject(project));
  }, [saving, changed]);
  useUnsent(saving.unsaved() || forms.unsaved());

  return (
    <PageFrame title="Settings" lead={s ? "Saved as you change it. What has a Save key waits for it." : !error && <Skeleton of="line" quiet />}>
      {error && <Notice tone="bad">The settings were not read: {error}</Notice>}
      {!s && !error && <Skeleton of="text" rows={12} />}
      {s && <SettingsBody s={s} project={project} section={section} saving={saving} forms={forms} />}
    </PageFrame>
  );
}
