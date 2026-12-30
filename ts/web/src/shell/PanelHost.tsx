import { useLayoutEffect, useRef, useState } from "preact/hooks";

import { AnswerSource } from "../../../gen/agents/v1/asks_pb";
import { AnsweredAsk } from "../agents/AnsweredAsk";
import { SidePanel } from "../kit/SidePanel";
import { readLink } from "../places";
import { back, backOver, onLink, over, type Shown, trail } from "../router";
import { nameOf, project } from "../store";
import { PanelQuestion } from "./Leaving";
import { NewTask } from "./NewTask";
import { answered, askClose, openedFrom, panel } from "./panels";
import "./panels.css";
import { focusTitle, nameOfPlace, Reading, useReading } from "./ReadingPanel";
import { RunAudit } from "./RunAudit";
import { StartTasks } from "./StartTasks";

const HEADS = {
  new: { title: "New task", lead: "It goes to the project's tracker." },
  start: { title: "Start tasks", lead: "Each task gets its own worktree and its own agent." },
  audit: { title: "Run an audit", lead: "An agent of its own reads how the work of a window fits together." },
};

/** The first thing the panel showed, by its address, while it is open. */
let firstShown = "";

/**
 * backTo is what gets the focus once the panel closed, null for what had it
 * before. A link can be drawn anew meanwhile, and after a reload nothing
 * opened the panel, so the same link is looked for, then the page's title.
 */
function backTo(): HTMLElement | null {
  const from = openedFrom();
  if (from === "own") return null;
  if (from?.isConnected && from !== document.body) return from;
  const page = document.querySelector(".f-main");
  const link = [...(page?.querySelectorAll<HTMLElement>("a[href]") ?? [])].find((a) => a.getAttribute("href") === firstShown);
  if (link) return link;
  const title = page?.querySelector<HTMLElement>("h1") ?? null;
  if (title && !title.hasAttribute("tabindex")) title.tabIndex = -1;
  return title;
}

/** wayTo names what the panel showed before: a task by its id, as on every other way back. */
function wayTo({ at, title }: Shown): string {
  const to = readLink(at);
  return (to.place.page !== "task" && title) || nameOfPlace(to);
}

/**
 * PanelHost is what opens over any page: a form, an answered question, or a
 * document or a task to read. It is one panel, so nothing stacks, and it stays
 * mounted, so that closing gives the focus back.
 */
export function PanelHost() {
  const form = panel.value;
  const ask = answered.value;
  const at = useReading();
  const body = useRef<HTMLDivElement>(null);
  const [titles, setTitles] = useState<Record<string, string>>({});
  const proj = project.value;

  if (at) firstShown = trail.value[0]?.at ?? over.value;
  const before = trail.value.at(-1);
  // what was open before anything was read stays under it, and the way back ends there
  const under = form ? HEADS[form].title : ask ? "the question" : "";
  const reads = !!at;
  const was = useRef(reads);
  useLayoutEffect(() => {
    if (was.current && !reads && under) focusTitle(body.current?.closest(".f-drawer"));
    was.current = reads;
  }, [reads]);
  const head = at
    ? { title: titles[over.value] || nameOfPlace(at), lead: undefined }
    : ask
      ? { title: ask.answeredBy === AnswerSource.CANCELLED ? "A question that closed" : "An answered question", lead: undefined }
      : { title: HEADS[form || "new"].title, lead: `In ${nameOf(proj)}. ${HEADS[form || "new"].lead}` };

  return (
    <SidePanel
      title={head.title}
      lead={head.lead}
      wide={!!at}
      links={
        at && (
          <span class="f-panel-links" onClick={onLink}>
            {(before || under) && (
              <button type="button" class="f-back" onClick={before ? backOver : back}>
                Back to {before ? wayTo(before) : under}
              </button>
            )}
            <a data-opens="page" href={over.value}>
              Open full page
            </a>
          </span>
        )
      }
      open={!!(form || ask || at)}
      backTo={backTo}
      onClose={askClose}
    >
      {/* the panel is drawn outside the frame, whose own handler keeps links in the app */}
      <div ref={body} class="f-panel-body" onClick={onLink}>
        <PanelQuestion />
        {under && (
          <div class="f-thing" hidden={reads} inert={reads}>
            {form === "new" && <NewTask project={proj} />}
            {form === "start" && <StartTasks project={proj} />}
            {form === "audit" && <RunAudit project={proj} />}
            {ask && <AnsweredAsk ask={ask} />}
          </div>
        )}
        {at && <Reading body={body} replaces={!!under} onTitle={(a, t) => setTitles((was) => (was[a] === t ? was : { ...was, [a]: t }))} />}
      </div>
    </SidePanel>
  );
}
