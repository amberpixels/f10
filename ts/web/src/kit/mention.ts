/** A Mention is an @ and the words after it, up to the cursor. */
export type Mention = { from: number; to: number; query: string };

/** The most words one searches for, so that the rest of a sentence is no search. */
const WORDS = 4;
const OPENS = /[\s([{<"'“‘«]/;

/**
 * mentionAt is the mention the cursor is at the end of. It starts a word, so
 * that an address such as me@example.com is none, and a path after the @ names
 * a file or a package.
 */
export function mentionAt(text: string, at: number): Mention | null {
  // a cursor inside a word is not at its end
  if (/^[\p{L}\p{N}_-]/u.test(text.slice(at))) return null;
  const line = text.lastIndexOf("\n", at - 1) + 1;
  for (let from = text.lastIndexOf("@", at - 1); from >= line && at > 0; from = from > 0 ? text.lastIndexOf("@", from - 1) : -1) {
    if (from > 0 && !OPENS.test(text[from - 1])) continue;
    const query = text.slice(from + 1, at);
    const words = query.split(/\s/);
    const double = /\s\s/.test(query);
    return /^[\p{L}\p{N}]/u.test(query) && !double && words.length <= WORDS && !words[0].includes("/") ? { from, to: at, query } : null;
  }
  return null;
}

/** inFence says whether a place in markdown is inside a fenced block of code. */
export function inFence(text: string, at: number): boolean {
  const before = text.slice(0, at).split("\n").slice(0, -1);
  return before.filter((l) => /^ {0,3}(```|~~~)/.test(l)).length % 2 === 1;
}

/**
 * insertText puts text over a part of a field as if it was typed. The browser's
 * own command is marked as deprecated, but nothing else keeps the field's undo.
 */
export function insertText(el: HTMLInputElement | HTMLTextAreaElement, from: number, to: number, text: string) {
  el.focus();
  el.setSelectionRange(from, to);
  if (typeof document.execCommand === "function" && document.execCommand("insertText", false, text)) return;
  el.setRangeText(text, from, to);
  el.setSelectionRange(from + text.length, from + text.length);
  el.dispatchEvent(new InputEvent("input", { bubbles: true, inputType: "insertText", data: text }));
}
