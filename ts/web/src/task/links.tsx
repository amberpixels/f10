import type { ComponentChildren } from "preact";

import { Icon, type IconName } from "../kit/Icon";
import "../kit/tone.css";
import { hrefTo, taskTitle } from "../store";
import { issueNumber, requestNumber, trackerOf, webAddress } from "./address";
import "./links.css";

/** What a task's links need: the API's TaskRef, or an id alone. */
export type TaskLike = { id: string; title?: string; url?: string };

/** What PrLink needs: the API's PrRef, or an address alone. */
export type PrLike = {
  number?: number;
  url?: string;
  state?: string;
  draft?: boolean;
  checks?: string;
  /** What a merged one still waits in: a task's id, else a branch. */
  heldBy?: string;
  /** The branch a merged one was delivered to. */
  landedOn?: string;
};

/**
 * TaskLink is a task, opening in this tab: its id, then its title. children
 * are its second lines, outside the link so that they can hold links.
 * inline is the form for running text, and idOnly leaves out a title that
 * stands beside it. opens is where a plain click leads: "over" the page for a
 * task that is only mentioned, as one in running text is, and to its own
 * "page" for a row of a list of tasks.
 */
export function TaskLink(props: { task: TaskLike; project: string; inline?: boolean; idOnly?: boolean; opens?: "over" | "page"; children?: ComponentChildren }) {
  const { task, project, inline, idOnly, opens = inline ? "over" : "page", children } = props;
  // with no title known it is the id alone: calling it untitled would be a guess
  const title = idOnly ? "" : task.title || taskTitle(project, task.id);
  const link = (
    <a class={inline ? "f-ref" : undefined} data-ref="task" data-opens={opens} href={hrefTo(project, { page: "task", task: task.id })}>
      <span class="f-id">{task.id}</span>
      {title && (
        <>
          {" "}
          <span class="t">{title}</span>
        </>
      )}
    </a>
  );
  if (inline) return link;
  return (
    <span class="f-task">
      {link}
      {children && <span class="m">{children}</span>}
    </span>
  );
}

/** PlainName stands where a TaskLink would, for a request that names no task: its link is beside it. */
export function PlainName({ title, children }: { title: string; children?: ComponentChildren }) {
  return (
    <span class="f-task">
      <span class="t">{title}</span>
      {children && <span class="m">{children}</span>}
    </span>
  );
}

const TASK_ID = /\b[A-Z][A-Z0-9]*-T?\d+\b/g;
/** An id, or an address with one in it, which stays whole. */
const NAMED = new RegExp(`https?://\\S+|${TASK_ID.source}`, "g");

/** fullText is text with the title of each task it names after its id. */
export const fullText = (text: string, project: string) => text.replace(TASK_ID, (id) => [id, taskTitle(project, id)].filter(Boolean).join(" "));

/**
 * MoveText is a line with each task it names as a link. only says which ids are
 * links, and without it all are. Its words are apart, so that a row can cut
 * them and leave the ids. draw is how they are drawn, plain without it.
 */
export function MoveText(props: { text: string; project: string; only?: (id: string) => boolean; draw?: (words: string) => ComponentChildren }) {
  const { text, project, only, draw } = props;
  const out: ComponentChildren[] = [];
  let from = 0;
  const words = (to?: number) => {
    const part = text.slice(from, to);
    // a comma between two ids is no word to cut
    if (part) out.push(<span class={part.trim().length > 2 ? "words" : undefined}>{draw ? draw(part) : part}</span>);
  };
  for (const m of text.matchAll(NAMED)) {
    if (m[0].startsWith("http") || (only && !only(m[0]))) continue;
    words(m.index);
    out.push(<TaskLink key={m.index} task={{ id: m[0] }} project={project} inline />);
    from = m.index + m[0].length;
  }
  words();
  return <>{out}</>;
}

/** prNumber is a request's number, read off its address when it has no other. */
export function prNumber(pr: PrLike): number {
  return pr.number || requestNumber(pr.url);
}

const CHECKS: Record<string, [IconName, string]> = { green: ["check", "f-ok"], red: ["cross", "f-bad"], pending: ["run", "f-agent"] };

/**
 * mergedAs is what a merged request says: "merged" once it was delivered, and
 * where it is while another task's request still has to land. One read as
 * merged before the board knows where to is plain, since it may be either.
 */
function mergedAs({ heldBy, landedOn }: PrLike): { icon?: IconName; word: string; hint: string } {
  if (heldBy) return { icon: "held", word: `in ${heldBy}`, hint: `Merged into ${heldBy}, which has not landed` };
  if (landedOn) return { icon: "merge", word: "merged", hint: `Merged to ${landedOn}` };
  return { word: "merged", hint: "Merged, and it is not known yet whether it was delivered" };
}

/** What a request's link shows, for PrLink and for a link in a text. */
export type RequestFace = {
  icon: IconName;
  name: string;
  state?: { word: string; icon?: IconName; class: string };
  checks?: { icon: IconName; class: string };
  hint?: string;
  /** The whole of it in words. */
  label: string;
};

/** faceOf is how a request looks. An open one has its checks, any other the word for its state, and one nobody read has neither. */
export function faceOf(pr: PrLike): RequestFace {
  const lab = /\/merge_requests\//.test(pr.url ?? "");
  const n = prNumber(pr);
  const name = (lab ? "MR" : "PR") + (n ? ` ${lab ? "!" : "#"}${n}` : "");
  const state = (pr.state ?? "").toLowerCase();
  const merged = state === "merged" ? mergedAs(pr) : undefined;
  const word = merged?.word ?? (state && state !== "open" ? state : pr.draft ? "draft" : "");
  const checks = word ? undefined : CHECKS[pr.checks ?? ""];
  const label = [`${name} on ${lab ? "GitLab" : "GitHub"}`, merged ? merged.hint.replace("M", "m") : word || state, checks && `checks ${pr.checks}`];
  return {
    icon: lab ? "gitlab" : "github",
    name,
    state: word ? { word, icon: merged?.icon, class: merged?.icon === "merge" ? "f-merged" : "f-muted" } : undefined,
    checks: checks && { icon: checks[0], class: checks[1] },
    hint: merged?.hint,
    label: label.filter(Boolean).join(", "),
  };
}

/** PrLink is a pull or merge request. */
export function PrLink({ pr }: { pr: PrLike }) {
  const url = webAddress(pr.url);
  const { icon, name, state, checks, hint, label } = faceOf({ ...pr, url });
  const inside = (
    <>
      <Icon name={icon} />
      <span class="w">{name}</span>
      {state && (
        <span class={`state ${state.class}`}>
          {state.icon && <Icon name={state.icon} size={14} />}
          <span class="word">{state.word}</span>
        </span>
      )}
      {checks && <Icon name={checks.icon} size={14} class={checks.class} />}
    </>
  );
  if (!url)
    return (
      <span class="f-ext" data-ref="pr" title={hint}>
        {inside}
        {checks && <span class="f-sr">checks {pr.checks}</span>}
      </span>
    );
  return (
    <a class="f-ext" data-ref="pr" href={url} target="_blank" rel="noopener noreferrer" aria-label={`${label}, opens in a new tab`} title={hint}>
      {inside}
      <Icon name="out" size={12} class="out" />
    </a>
  );
}

/**
 * ExternalLink leaves f10: the site's mark, its name and an arrow. compact
 * drops the name for the eye alone. label is the whole name where the words
 * shown are not enough.
 */
export function ExternalLink(props: { href: string; icon: IconName; name: string; label?: string; compact?: boolean }) {
  const url = webAddress(props.href);
  if (!url) return null;
  return (
    <a
      class="f-ext"
      href={url}
      target="_blank"
      rel="noopener noreferrer"
      aria-label={`${props.label ?? props.name}, opens in a new tab`}
      // not the kit's Tooltip, which would run a machine for every row of a list
      title={props.compact ? props.name : undefined}
    >
      <Icon name={props.icon} />
      {!props.compact && <span class="w">{props.name}</span>}
      <Icon name="out" size={12} class="out" />
    </a>
  );
}

/** TrackerLink is the task in its tracker, nothing for a task with no web address. */
export function TrackerLink({ task, compact }: { task: TaskLike; compact?: boolean }) {
  const url = webAddress(task.url);
  if (!url) return null;
  const { icon, site } = trackerOf(url);
  const issue = issueNumber(url);
  if (compact || !issue) return <ExternalLink href={url} icon={icon} name={site} label={compact ? `${task.id} in ${site}` : undefined} compact={compact} />;
  return <ExternalLink href={url} icon={icon} name={`Issue #${issue}`} label={`Issue #${issue} on ${site}`} />;
}

/** landedWord is how a finished task ended: merged, merged into the task that still holds its request, or with none. */
export const landedWord = (pr?: PrLike) => (!pr ? "Finished" : pr.heldBy ? `Merged into ${pr.heldBy}` : "Merged");

/** RowLinks is where else a row's task lives, each link in a place of its own. only leaves out the tracker, in a list that shows none. */
export function RowLinks({ pr, task, only }: { pr?: PrLike; task?: TaskLike; only?: "pr" }) {
  return (
    <span class="links">
      <span class="pr">{pr && <PrLink pr={pr} />}</span>
      {!only && <span class="tracker">{task && <TrackerLink task={task} compact />}</span>}
    </span>
  );
}
