import { useLayoutEffect, useRef } from "preact/hooks";

import type { Children } from "./types";

/** The states a pointer or a keyboard makes, each with the word a sample asks for it by. */
const STATES: [RegExp, string][] = [
  [/:hover(?![\w-])/g, "hover"],
  [/:focus-visible(?![\w-])/g, "focus"],
  [/:active(?![\w-])/g, "pressed"],
];

type Rules = Pick<CSSStyleSheet, "cssRules" | "insertRule">;

/**
 * pinStates copies each rule for a hovered, focused or pressed part beside
 * itself, with an attribute in the state's place, so that a sample can show the
 * state at rest. The attribute weighs what the state weighs, and the copy comes
 * right after its rule, so the same rule wins as in the app.
 */
export function pinStates(list: Iterable<Rules> = document.styleSheets) {
  for (const rules of list) {
    for (let i = rules.cssRules.length - 1; i >= 0; i--) {
      const rule = rules.cssRules[i];
      if ("selectorText" in rule) {
        const { selectorText, style } = rule as CSSStyleRule;
        const pinned = STATES.reduce((s, [state, word]) => s.replace(state, `[data-as~="${word}"]`), selectorText);
        if (pinned !== selectorText) rules.insertRule(`${pinned} { ${style.cssText} }`, i + 1);
      } else if ("cssRules" in rule) {
        pinStates([rule as unknown as Rules]);
      }
    }
  }
}

/** As shows what it holds hovered, focused or pressed. of finds the part that is, the first control unless said. */
export function As({ state, of = "button, input, textarea, a", children }: Children & { state: "hover" | "focus" | "pressed"; of?: string }) {
  const at = useRef<HTMLSpanElement>(null);
  useLayoutEffect(() => at.current?.querySelector(of)?.setAttribute("data-as", state));
  return (
    <span ref={at} class="d-as">
      {children}
    </span>
  );
}

/** Row is samples beside each other, each under a word on what it is. */
export function Row({ children }: Children) {
  return <div class="d-row">{children}</div>;
}

/** Named is one of a Row's samples with its word. */
export function Named({ name, children }: Children & { name: string }) {
  return (
    <figure class="d-named">
      {children}
      <figcaption>{name}</figcaption>
    </figure>
  );
}
