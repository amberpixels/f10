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

describe("the base sheet", () => {
  const css = readFileSync(resolve(__dirname, "base.css"), "utf8").replace(/\/\*[\s\S]*?\*\//g, "");

  it("lets a project's heading font reach every heading", () => {
    // a font shorthand after it would set the body font again
    const last = [...css.matchAll(/(?:^|\n)((?:h[1-3],?\s*)+)\{([^}]*)\}/g)].at(-1);
    expect(last?.[1].match(/h[1-3]/g)).toEqual(["h1", "h2", "h3"]);
    expect(last?.[2].trim()).toBe("font-family: var(--font-heading, var(--font-body));");
  });

  it("styles no class, so no part is restyled by a name it happens to use", () => {
    expect(css).not.toMatch(/\.[a-z][\w-]*[^;{}]*\{/i);
  });
});
