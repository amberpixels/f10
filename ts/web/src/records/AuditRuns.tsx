import { useEffect, useRef, useState } from "preact/hooks";

import { type SkillRun, SkillRunState } from "../../../gen/f10/v1/runs_pb";
import { message, P } from "../api";
import { ago } from "../format";
import { Button } from "../kit/Button";
import { Notice } from "../kit/Notice";
import "../kit/tone.css";
import { caller, can } from "../session";
import { AUDIT, isOver, skillLine, skillState, skillTitle } from "../skills";
import { agents, api, hrefTo, refreshAgents, refreshSkills, skillsOf } from "../store";
import "../task/rows.css";

// a run raises no event as it goes on, so the page reads until its report is in. A stopped one can go on in its terminal
const POLL_MS = 5000;

/** AuditRuns is the audits that were started and not closed, over the saved ones. onReport hears of each report that was saved. */
export function AuditRuns({ project, onReport }: { project: string; onReport: () => void }) {
  const runs = (skillsOf()?.runs ?? []).filter((r) => r.skill === AUDIT);
  const going = runs.some((r) => r.state !== SkillRunState.REPORTED);

  useEffect(() => {
    void refreshSkills(project);
    void refreshAgents();
    const seen = () => document.visibilityState === "visible" && void refreshSkills(project);
    document.addEventListener("visibilitychange", seen);
    return () => document.removeEventListener("visibilitychange", seen);
  }, [project]);
  useEffect(() => {
    if (!going) return;
    const t = setInterval(() => {
      if (document.visibilityState === "visible") void refreshSkills(project);
    }, POLL_MS);
    return () => clearInterval(t);
  }, [project, going]);

  const reports = runs.map((r) => r.report).join("\n");
  const seen = useRef(reports);
  useEffect(() => {
    if (seen.current === reports) return;
    seen.current = reports;
    if (reports.trim()) onReport();
  }, [reports]);

  const [busy, setBusy] = useState("");
  const [said, setSaid] = useState<{ tone: "warn" | "bad"; text: string } | null>(null);
  const close = async (r: SkillRun) => {
    if (busy) return;
    setBusy(r.branch);
    setSaid(null);
    try {
      const { kept } = await api.runs.closeSkill({ project, skill: r.skill });
      if (kept) setSaid({ tone: "warn", text: `Closed, and ${kept}.` });
    } catch (e) {
      setSaid({ tone: "bad", text: `It was not closed: ${message(e)}` });
    }
    await refreshSkills(project);
    setBusy("");
  };

  if (runs.length === 0 && !said) return null;
  return (
    <section aria-label="Started audits">
      <ul class="f-rows">
        {runs.map((r) => {
          const [word, tone] = skillState(r);
          const pane = agents.value?.find((a) => a.name === r.agent)?.paneId;
          return (
            <li key={r.branch} data-run={r.branch}>
              <span class={`word ${tone}`}>{word}</span>
              <div class="grow">
                <b>{skillTitle(r)}</b>
                <p class="f-muted">{skillLine(r)}</p>
                <p>
                  {r.state === SkillRunState.ASKING && <a href={hrefTo(project, { page: "notifications" })}>Answer it in Notifications</a>}
                  {r.report && <a href={hrefTo(project, { page: "audit", name: r.report })}>Read its report</a>}{" "}
                  {pane && r.state !== SkillRunState.ASKING && <a href={hrefTo(project, { page: "agents" }, { a: pane })}>See its agent</a>}
                </p>
              </div>
              <span class="f-small f-muted">Started {ago(r.started)}</span>
              {isOver(r) && can(caller.value, P.closeSkill) && (
                <Button kind="quiet" busy={busy === r.branch} busyLabel="Closing" onClick={() => void close(r)}>
                  Close
                </Button>
              )}
            </li>
          );
        })}
      </ul>
      {said && <Notice tone={said.tone}>{said.text}</Notice>}
    </section>
  );
}
