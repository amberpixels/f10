import { timestampDate } from "@bufbuild/protobuf/wkt";
import { useEffect, useRef, useState } from "preact/hooks";

import type { FinishedTask } from "../../../gen/f10/v1/now_pb";
import { message, P } from "../api";
import { NowTemplate, type Link } from "../custom/host";
import { blocksOf, dashboardOf, fileReader, layoutOf, templateOf } from "../custom/look";
import { addDays, dateIn, longDate, shortDate } from "../day";
import { clockTime } from "../format";
import { EmptyState } from "../kit/EmptyState";
import { Notice } from "../kit/Notice";
import { Skeleton } from "../kit/Skeleton";
import "../now/now.css";
import { ViewOptions } from "../now/ViewOptions";
import { listingOfDay, type Listing } from "../now/read";
import { caller, can } from "../session";
import type { How } from "../places";
import { PageFrame } from "../shell/PageFrame";
import { api, dayChanged, hrefTo, rememberRequests, rememberTitles } from "../store";
import { landedWord, RowLinks, TaskLink } from "../task/links";
import { ListingBody, NOW_BLOCKS, NOW_KNOWN, remember } from "./Now";

/** How many dates one page of the list covers. */
const SPAN = 14;

const zoneHere = () => Intl.DateTimeFormat().resolvedOptions().timeZone;

/** byDate groups what landed by its date in zone, the newest date and the newest landing first. */
export function byDate(tasks: FinishedTask[], zone: string): { date: string; tasks: FinishedTask[] }[] {
  const out = new Map<string, FinishedTask[]>();
  for (const t of tasks) {
    if (!t.landedAt) continue;
    // the daemon counts work past midnight for the day before, where the project has working days
    const date = t.date || dateIn(zone, timestampDate(t.landedAt).getTime());
    out.set(date, [t, ...(out.get(date) ?? [])]);
  }
  return [...out].map(([date, list]) => ({ date, tasks: list })).sort((a, b) => (a.date < b.date ? 1 : -1));
}

function Landed({ tasks, project }: { tasks: FinishedTask[]; project: string }) {
  return (
    <ul class="f-tasks">
      {tasks.map(
        (t) =>
          t.task && (
            // a task can land twice, with two requests or, reopened, with none
            <li key={`${t.task.id} ${t.pr?.number} ${t.landedAt?.seconds}`} class="f-row" data-task={t.task.id}>
              <TaskLink task={t.task} project={project}>
                <span class="f-muted">
                  {landedWord(t.pr)} at {clockTime(t.landedAt)}
                </span>
              </TaskLink>
              <RowLinks pr={t.pr} only="pr" />
            </li>
          ),
      )}
    </ul>
  );
}

/**
 * FinishedView is what landed, by date. With date it is that one, with the
 * Day saved for it before Now, else two weeks that end at until.
 */
export function FinishedView(props: { project: string; date: string; until: string; builtin?: boolean; link?: Link }) {
  const { project, date } = props;
  const [zone] = useState(zoneHere);
  // the daemon's word, once it answered: past midnight a project with working days is still on the day before
  const [answered, setAnswered] = useState("");
  const today = answered || dateIn(zone, Date.now());
  const to = date || props.until || today;
  const from = date || addDays(to, 1 - SPAN);
  const [landed, setLanded] = useState<FinishedTask[] | null>(null);
  const [saved, setSaved] = useState<Listing | null>(null);
  const [error, setError] = useState("");
  const [dayError, setDayError] = useState("");
  // the newest saved Day, which the list has no landing to lead to
  const [lastDay, setLastDay] = useState("");
  const c = caller.value;
  const mayRead = can(c, P.finished);
  const mayDay = can(c, P.day);

  useEffect(() => {
    let gone = false;
    let asked = 0;
    const read = async () => {
      const mine = ++asked;
      try {
        const res = await api.now.getFinished({ project, from, to, zone });
        if (gone || mine !== asked) return;
        rememberRequests(res.tasks.map((t) => t.pr));
        rememberTitles(
          project,
          res.tasks.flatMap((t) => (t.task ? [t.task] : [])),
        );
        setLanded(res.tasks);
        setAnswered(res.today);
        setError("");
      } catch (e) {
        if (!gone && mine === asked) setError(message(e));
      }
    };
    if (mayRead) void read();
    if (mayDay)
      api.day
        .getDay({ project, date: date || today, asSaved: true })
        .then(({ day }) => {
          if (gone || !day) return;
          if (!date) return setLastDay(day.saved ? day.date : day.earlier);
          const l = listingOfDay(day);
          remember(project, l);
          setSaved(l);
        })
        .catch((e) => !gone && date && setDayError(message(e)));
    // a signal calls its subscriber once on subscribing, which is no change
    let first = true;
    const stop = dayChanged.subscribe(() => {
      if (!first && mayRead) void read();
      first = false;
    });
    return () => {
      gone = true;
      stop();
    };
  }, [project, from, to, mayRead, mayDay]);

  const at = (date?: string, how?: How) => hrefTo(project, { page: "finished", date }, how);
  const day = saved?.saved;
  const hasDay = !!day && (day.saved || day.tasks.length > 0 || day.moved.length > 0);
  const declared = hasDay ? templateOf(project, "now") : "";
  const template = props.builtin ? "" : declared;
  const now = useRef(Date.now()).current;
  const blocks = blocksOf(project, "now", NOW_BLOCKS, NOW_KNOWN);
  const named = !!layoutOf(project, "now")?.includes("timeline");
  const builtin = saved && <ListingBody listing={saved} project={project} now={now} blocks={blocks} named={named} />;
  const view = <ViewOptions timeline={blocks.includes("timeline")} list={blocks.includes("cards")} named={named} />;
  const later = addDays(to, SPAN) > today ? "" : addDays(to, SPAN);

  return (
    <PageFrame title={date ? longDate(date, today) : "What was finished"} lead={date ? "What was finished on this day." : `${shortDate(from)} to ${shortDate(to)}, the newest first.`}
      end={hasDay && !template && view}
    >
      <nav class="f-finished-nav" aria-label="Other dates">
        <a href={hrefTo(project, { page: "home" })}>Back to Home</a>
        {date ? (
          <>
            <a href={at("", { until: date })}>All dates</a>
            {day?.earlier && <a href={at(day.earlier)}>Earlier plan: {shortDate(day.earlier)}</a>}
            {day?.later && <a href={at(day.later)}>Later plan: {shortDate(day.later)}</a>}
            {declared && (
              <a href={at(date, { builtin: template && "1" })}>{template ? "Built-in page" : "Project's page"}</a>
            )}
          </>
        ) : (
          <>
            <a href={at("", { until: addDays(from, -1) })}>Earlier</a>
            {to < today && <a href={at("", { until: later })}>Later</a>}
            {lastDay && <a href={at(lastDay)}>Last saved plan: {shortDate(lastDay)}</a>}
          </>
        )}
      </nav>
      {!mayRead && <Notice tone="warn">This device may not read what was finished.</Notice>}
      {error && <Notice tone="bad">What was finished was not read: {error}</Notice>}
      {mayRead && !landed && !error && <Skeleton of="tasks" />}
      {landed?.length === 0 && <EmptyState title={date ? "Nothing was finished on this day" : "Nothing was finished in these two weeks"} />}
      {landed && date && landed.length > 0 && <Landed tasks={[...landed].reverse()} project={project} />}
      {landed &&
        !date &&
        byDate(landed, zone).map((g) => (
          <section key={g.date} data-date={g.date}>
            <h2 class="f-finished-date">
              <a href={at(g.date)}>{longDate(g.date, today)}</a> <span class="f-muted">{g.tasks.length}</span>
            </h2>
            <Landed tasks={g.tasks} project={project} />
          </section>
        ))}
      {dayError && <Notice tone="bad">The plan of this day was not read: {dayError}</Notice>}
      {saved && hasDay && (
        <section class="f-now" data-saved-day>
          <h2 class="part">The plan of this day, as it was saved</h2>
          {template ? (
            <NowTemplate
              project={project}
              template={template}
              listing={saved}
              now={now}
              theme={dashboardOf(project)?.theme}
              read={fileReader(project)}
              // what stands in for a template that has no saved Day keeps its view
              builtin={
                <div class="f-now">
                  <div class="tools">{view}</div>
                  {builtin}
                </div>
              }
              builtinHref={at(date, { builtin: "1" })}
              link={props.link}
            />
          ) : (
            builtin
          )}
        </section>
      )}
    </PageFrame>
  );
}
