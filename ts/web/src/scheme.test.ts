import { readFileSync } from "node:fs";
import { resolve } from "node:path";

import { afterEach, describe, expect, it, vi } from "vitest";

import { followScheme, scheme } from "./scheme";

afterEach(() => {
  vi.unstubAllGlobals();
  document.documentElement.removeAttribute("data-theme");
  scheme.value = "light";
});

describe("the colour scheme", () => {
  it("is the system's, and changes with it until it is stopped", () => {
    const system = Object.assign(new EventTarget(), { matches: true });
    vi.stubGlobal("matchMedia", () => system);
    const stop = followScheme();
    expect(document.documentElement.dataset.theme).toBe("dark");
    expect(scheme.value).toBe("dark");

    system.matches = false;
    system.dispatchEvent(new Event("change"));
    expect(document.documentElement.dataset.theme).toBe("light");
    expect(scheme.value).toBe("light");

    stop();
    system.matches = true;
    system.dispatchEvent(new Event("change"));
    expect(scheme.value).toBe("light");
  });
});

describe("the stylesheet", () => {
  const css = readFileSync(resolve(__dirname, "style.css"), "utf8").replace(/\/\*[\s\S]*?\*\//g, "");

  it("never draws words in yellow, which means the reader's own move", () => {
    expect(css).not.toMatch(/[\s{;]color: var\(--accent\)/);
  });

  it("lets a project's heading font reach every heading", () => {
    // a font shorthand after it would set the body font again
    const last = [...css.matchAll(/(?:^|\n)((?:h[1-3],?\s*)+)\{([^}]*)\}/g)].at(-1);
    expect(last?.[1].match(/h[1-3]/g)).toEqual(["h1", "h2", "h3"]);
    expect(last?.[2].trim()).toBe("font-family: var(--font-heading, var(--font-body));");
  });

  it("leaves the choice of scheme to the root's attribute", () => {
    expect(css).not.toContain("prefers-color-scheme");
  });

  it("takes its colours from the tokens", () => {
    // the Day's group colours are a set of their own, and a report is a document on its own white page
    const own = /(--g[0-2]: |var\(--g[0-2], )#[0-9a-f]{6}/g;
    const rest = css.replace(own, "").replace(/\.report \{[^}]*\}/, "");
    expect(rest.match(/#[0-9a-f]{3,8}\b|\b(rgb|hsl)a?\(/gi)).toBeNull();
  });
});
