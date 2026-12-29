import type { ComponentChildren } from "preact";

import { Icon, type IconName } from "../kit/Icon";
import "../kit/tone.css";
import { href as pageHref } from "../router";
import { taskTitle } from "../store";
import "./links.css";

/** What a task's links need: the API's TaskRef, or an id alone. */
export type TaskLike = { id: string; title?: string; url?: string };

/** What PrLink needs: the API's PrRef, or an address alone. */
export type PrLike = { number?: number; url?: string; state?: string; draft?: boolean; checks?: string };

/**
 * TaskLink is a task, opening in this tab: its id, then its title. children
 * are its second lines, outside the link so that they can hold links.
 * inline is the form for running text.
 */
export function TaskLink(props: { task: TaskLike; project: string; inline?: boolean; children?: ComponentChildren }) {
  const { task, project, inline, children } = props;
  // with no title known it is the id alone: calling it untitled would be a guess
  const title = task.title || taskTitle(project, task.id);
  const link = (
    <a class={inline ? "f-ref" : undefined} data-ref="task" href={pageHref("/task", { p: project, t: task.id })}>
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

/** MoveText is a line with each task it names as a link. */
export function MoveText({ text, project }: { text: string; project: string }) {
  const out: ComponentChildren[] = [];
  let from = 0;
  for (const m of text.matchAll(TASK_ID)) {
    out.push(text.slice(from, m.index), <TaskLink key={m.index} task={{ id: m[0] }} project={project} inline />);
    from = m.index + m[0].length;
  }
  out.push(text.slice(from));
  return <>{out}</>;
}

/** webAddress is url when a browser should open it, else "": a tracker of files gives a path. */
const webAddress = (url = "") => (/^https?:\/\//i.test(url) ? url : "");

/** prNumber is a request's number, read off its address when it has no other. */
export function prNumber(pr: PrLike): number {
  if (pr.number) return pr.number;
  const m = /\/(?:pull|merge_requests)\/(\d+)/.exec(pr.url ?? "");
  return m ? Number(m[1]) : 0;
}

const CHECKS: Record<string, [IconName, string]> = { green: ["check", "f-ok"], red: ["cross", "f-bad"], pending: ["run", "f-agent"] };

/**
 * PrLink is a pull or merge request. An open one shows its checks, any other
 * the word for its state, and one whose state nobody read says nothing of it.
 */
export function PrLink({ pr }: { pr: PrLike }) {
  const url = webAddress(pr.url);
  const lab = /\/merge_requests\//.test(url);
  const n = prNumber(pr);
  const name = (lab ? "MR" : "PR") + (n ? ` ${lab ? "!" : "#"}${n}` : "");
  const state = (pr.state ?? "").toLowerCase();
  const word = state && state !== "open" ? state : pr.draft ? "draft" : "";
  const checks = word ? undefined : CHECKS[pr.checks ?? ""];
  const inside = (
    <>
      <Icon name={lab ? "gitlab" : "github"} />
      <span class="w">{name}</span>
      {word && <span class={word === "merged" ? "f-merged" : "f-muted"}>{word}</span>}
      {checks && <Icon name={checks[0]} size={14} class={checks[1]} />}
    </>
  );
  if (!url)
    return (
      <span class="f-ext" data-ref="pr">
        {inside}
        {checks && <span class="f-sr">checks {pr.checks}</span>}
      </span>
    );
  const label = [`${name} on ${lab ? "GitLab" : "GitHub"}`, word || state, checks && `checks ${pr.checks}`, "opens in a new tab"];
  return (
    <a class="f-ext" data-ref="pr" href={url} target="_blank" rel="noopener noreferrer" aria-label={label.filter(Boolean).join(", ")}>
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

/** trackerOf names the site a task's address is on. One it does not know goes by its host name. */
export function trackerOf(url: string): { icon: IconName; site: string } {
  const { hostname, pathname } = new URL(url);
  const on = (name: string) => new RegExp(`(^|\\.)${name}\\.`).test(hostname);
  if (on("notion")) return { icon: "notion", site: "Notion" };
  if (on("linear")) return { icon: "linear", site: "Linear" };
  if (on("github")) return { icon: "github", site: "GitHub" };
  // a GitLab of one's own can have any host name, but not another path
  if (on("gitlab") || pathname.includes("/-/")) return { icon: "gitlab", site: "GitLab" };
  return { icon: "file", site: hostname };
}

/** TrackerLink is the task in its tracker, nothing for a task with no web address. */
export function TrackerLink({ task, compact }: { task: TaskLike; compact?: boolean }) {
  const url = webAddress(task.url);
  if (!url || !URL.canParse(url)) return null;
  const { icon, site } = trackerOf(url);
  const issue = /\/(?:issues|work_items)\/(\d+)/.exec(url)?.[1];
  if (compact || !issue) return <ExternalLink href={url} icon={icon} name={site} label={compact ? `${task.id} in ${site}` : undefined} compact={compact} />;
  return <ExternalLink href={url} icon={icon} name={`Issue #${issue}`} label={`Issue #${issue} on ${site}`} />;
}
