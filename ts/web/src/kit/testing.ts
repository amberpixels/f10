import { type ComponentChild, render } from "preact";

const roots: Element[] = [];

/** mount draws node in the page. */
export function mount(node: ComponentChild): HTMLElement {
  const root = document.createElement("div");
  document.body.append(root);
  roots.push(root);
  render(node, root);
  return root;
}

export function unmountAll() {
  for (const r of roots.splice(0)) {
    render(null, r);
    r.remove();
  }
}

/** How many short waits settled makes, more than the longest chain of effect, frame and render. */
const HOPS = 8;

/**
 * settled waits for a Zag machine: its effects, its focus frames and the
 * render after them. Each starts the next, so one long sleep is not enough:
 * on a busy machine it ends late, with the chain only begun.
 */
export async function settled(ms = 60): Promise<void> {
  for (let i = 0; i < HOPS; i++) {
    await new Promise((r) => setTimeout(r, ms / HOPS));
    await new Promise((r) => requestAnimationFrame(r));
  }
}

/** press sends a key to what holds the focus, as a keyboard does, and waits. It returns whether the browser's own answer was stopped. */
export async function press(key: string): Promise<boolean> {
  const e = new KeyboardEvent("keydown", { key, code: key === " " ? "Space" : key, bubbles: true, cancelable: true, composed: true });
  (document.activeElement ?? document.body).dispatchEvent(e);
  await settled();
  return e.defaultPrevented;
}

/** type puts text in an input one letter at a time, over what it holds. */
export async function type(el: HTMLInputElement | HTMLTextAreaElement, text: string) {
  el.focus();
  for (let i = text ? 1 : 0; i <= text.length; i++) {
    el.value = text.slice(0, i);
    el.dispatchEvent(new InputEvent("input", { bubbles: true, inputType: "insertText" }));
  }
  await settled();
}

/** leave is the focus going elsewhere, after the change event of what was typed. */
export async function leave(el: HTMLInputElement | HTMLTextAreaElement) {
  el.dispatchEvent(new Event("change", { bubbles: true }));
  el.blur();
  await settled();
}

export const q = <T extends Element = HTMLElement>(sel: string, root: ParentNode = document) => root.querySelector(sel) as T;

/** marked is the text of the option or item a list has marked. */
export const marked = () => q("[data-highlighted]")?.textContent ?? "";
