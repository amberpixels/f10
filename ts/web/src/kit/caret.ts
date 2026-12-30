/** What decides where a letter of a field stands. */
const STYLES = [
  "font-family", "font-size", "font-style", "font-weight", "font-stretch", "font-variant", "font-feature-settings", "font-kerning",
  "letter-spacing", "word-spacing", "line-height", "text-indent", "text-transform", "text-align", "tab-size", "direction",
  "padding-top", "padding-right", "padding-bottom", "padding-left",
];

/** caretRect is where the letter at index is on the screen, measured on a hidden copy because a field does not say. */
export function caretRect(el: HTMLInputElement | HTMLTextAreaElement, index: number): DOMRect {
  const style = getComputedStyle(el);
  const several = el instanceof HTMLTextAreaElement;
  const copy = document.createElement("div");
  for (const name of STYLES) copy.style.setProperty(name, style.getPropertyValue(name));
  Object.assign(copy.style, {
    position: "fixed",
    top: "0",
    left: "0",
    visibility: "hidden",
    boxSizing: "border-box",
    // without the scrollbar, which narrows the lines
    width: several ? `${el.clientWidth}px` : "max-content",
    whiteSpace: several ? "pre-wrap" : "pre",
    overflowWrap: "break-word",
  });
  copy.setAttribute("aria-hidden", "true");
  copy.textContent = el.value.slice(0, index);
  const mark = document.createElement("span");
  // the rest of its word, or the word would break elsewhere
  mark.textContent = el.value.slice(index) || ".";
  copy.append(mark);
  document.body.append(copy);
  const { offsetLeft: x, offsetTop: y } = mark;
  copy.remove();

  const box = el.getBoundingClientRect();
  const left = Math.min(Math.max(box.left + el.clientLeft + x - el.scrollLeft, box.left), box.right);
  if (!several) return new DOMRect(left, box.top, 0, box.height);
  const line = parseFloat(style.lineHeight) || parseFloat(style.fontSize) * 1.4 || 0;
  const top = Math.min(Math.max(box.top + el.clientTop + y - el.scrollTop, box.top), Math.max(box.top, box.bottom - line));
  return new DOMRect(left, top, 0, line);
}
