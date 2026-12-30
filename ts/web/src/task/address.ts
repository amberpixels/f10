import type { IconName } from "../kit/Icon";

/** webAddress is url when a browser should open it, else "": a tracker of files gives a path. */
export const webAddress = (url = "") => (/^https?:\/\//i.test(url) && URL.canParse(url) ? url : "");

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

const ISSUE = /\/(?:issues|work_items)\/(\d+)\/?$/;

/** issueNumber is the number in an issue's address, "" for any other. */
export const issueNumber = (url: string) => ISSUE.exec(URL.canParse(url) ? new URL(url).pathname : "")?.[1] ?? "";

/** requestNumber is the number in a pull or merge request's address, 0 for any other. */
export const requestNumber = (url = "") => Number(/\/(?:pull|merge_requests)\/(\d+)/.exec(url)?.[1] ?? 0);

/** plainAddress is an address without what does not change where it leads, to compare two. */
export const plainAddress = (url: string) => (URL.canParse(url) ? `${new URL(url).origin}${new URL(url).pathname.replace(/\/+$/, "")}` : url);

const LONGEST = 40;
const cut = (s: string, n: number) => (s.length > n ? `${s.slice(0, n - 3)}...` : s);

const readable = (part = "") => {
  try {
    return decodeURIComponent(part);
  } catch {
    return part;
  }
};

/** shortName is what a link shows in place of its address. A request's name is PrLink's. */
export function shortName(url: string): string {
  const { icon, site } = trackerOf(url);
  const { host, pathname } = new URL(url);
  const parts = pathname.split("/").filter(Boolean).map(readable);
  const last = parts.at(-1) ?? "";
  const issue = issueNumber(url);
  if (issue) return `Issue #${issue}`;
  if (icon === "notion") {
    // a page's address ends in its title and a key of 32 letters, or in the task's id
    const title = /^[A-Z][A-Z0-9]*-\d+$/.test(last) ? last : last.replace(/-?[0-9a-f]{32}$/i, "").replaceAll("-", " ");
    return title ? cut(title, LONGEST) : site;
  }
  if (icon === "linear") return parts[parts.indexOf("issue") + 1] && parts.includes("issue") ? parts[parts.indexOf("issue") + 1] : site;
  if (icon === "github" || icon === "gitlab") {
    const sha = /\/commit\/([0-9a-f]{7,40})$/.exec(pathname)?.[1];
    if (sha) return `Commit ${sha.slice(0, 7)}`;
    if (icon === "github" && parts.length === 2) return parts.join("/");
  }
  const whole = [host.replace(/^www\./, ""), ...parts].join("/");
  return whole.length <= LONGEST ? whole : `${host.replace(/^www\./, "")}/.../${cut(last, LONGEST - 10)}`;
}
