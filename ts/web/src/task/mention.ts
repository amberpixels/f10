import type { TaskRef } from "../../../gen/f10/v1/tasks_pb";
import { webAddress } from "./address";

/** onTracker says whether anyone but this machine knows the task. */
export const onTracker = (t: { id: string }) => !/-T\d+$/i.test(t.id);

/** What stands in code: the title's own code, and an @ with a name, because GitHub would notify that person. */
const KEPT = /`[^`]+`|(?<![\p{L}\p{N}])@[\p{L}\p{N}][\w-]*(?:\/[\w.-]+)?/gu;

const plain = (text: string) => text.replace(/[\\`*_[\]<>~]/g, "\\$&");

/** markdownTitle is a title that reads the same in markdown, with every @name in code. */
export function markdownTitle(title: string): string {
  const text = title.replace(/\s+/g, " ").trim();
  let out = "";
  let from = 0;
  for (const m of text.matchAll(KEPT)) {
    out += plain(text.slice(from, m.index)) + (m[0].startsWith("`") ? m[0] : `\`${m[0]}\``);
    from = m.index + m[0].length;
  }
  return out + plain(text.slice(from));
}

/** forTracker is a task as a link, for a text people read in the tracker. With no web address it is the id and the title alone. */
export function forTracker(t: Pick<TaskRef, "id" | "title" | "url">): string {
  const title = markdownTitle(t.title);
  const name = title ? `${t.id}: ${title}` : t.id;
  const url = webAddress(t.url).replace(/[()<>\s\\]/g, (c) => `%${c.charCodeAt(0).toString(16).padStart(2, "0").toUpperCase()}`);
  return url ? `[${name}](${url})` : name;
}
