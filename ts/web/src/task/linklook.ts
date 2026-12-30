import { iconHTML } from "../kit/Icon";
import type { LinkLook, LookOf } from "../markdown";
import { hrefTo, requestAt, taskAt, taskTitle } from "../store";
import { requestNumber, shortName, trackerOf, webAddress } from "./address";
import { faceOf } from "./links";

const escape = (s: string) => s.replace(/[&<>"]/g, (c) => `&#${c.charCodeAt(0)};`);

/** Keeps an icon on the line of the word beside it. */
const JOINED = "&#8288;";

const leaves = JOINED + '<span class="f-sr">, opens in a new tab</span>' + iconHTML({ name: "out", size: 12, class: "out" });

/** lookIn draws the links of a text of project as the page's header draws them. It asks nobody for anything. */
export function lookIn(project: string): LookOf {
  return (href, words): LinkLook | undefined => {
    if (!webAddress(href)) return undefined;

    const task = taskAt(project, href, words);
    // a project with no name here has no page to lead to, so the link stays the tracker's
    const to = task && hrefTo(project, { page: "task", task });
    if (to) {
      const title = taskTitle(project, task);
      const name = `<span class="f-id">${escape(task)}</span>${title && ` ${escape(title)}`}`;
      return { href: to, out: false, name: words ? undefined : name };
    }

    const request = requestNumber(href) > 0;
    const face = request ? faceOf(requestAt(href) ?? { url: href }) : undefined;
    let state = "";
    if (face?.state) {
      const { word, icon, class: tone } = face.state;
      state = `<span class="state ${tone}">${icon ? iconHTML({ name: icon, size: 14 }) : ""}${escape(word)}</span>`;
    } else if (face?.checks) {
      state = `${iconHTML({ name: face.checks.icon, size: 14, class: face.checks.class })}<span class="f-sr"> ${escape(face.label.split(", ").at(-1) ?? "")}</span>`;
    }
    return {
      href,
      out: true,
      hint: [face?.hint, href].filter(Boolean).join(". "),
      before: iconHTML({ name: face?.icon ?? trackerOf(href).icon }) + JOINED,
      name: words ? undefined : escape(face?.name ?? shortName(href)),
      after: state + leaves,
    };
  };
}
