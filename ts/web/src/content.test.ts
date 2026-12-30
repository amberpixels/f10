import { describe, expect, it, vi } from "vitest";

import { inlineImages, isRelative, normalize } from "./demo";
import { renderMarkdown } from "./markdown";
import { guardMoves, navigate, onBack, onLink, route } from "./router";
import { mainOf, projectLabel, sameProject } from "./format";

describe("renderMarkdown", () => {
  it("escapes raw HTML", () => {
    const html = renderMarkdown("# Plan\n\n<script>alert(1)</script><img src=x onerror=alert(1)>");
    expect(html).toContain("<h1>Plan</h1>");
    expect(html).not.toContain("<script>");
    expect(html).not.toContain("<img");
  });

  it("puts a text's title below the one of the page it stands on", () => {
    expect(renderMarkdown("# Plan\n\n## Stages", true)).toBe("<h2>Plan</h2>\n<h2>Stages</h2>\n");
  });

  it("opens links in a new tab", () => {
    expect(renderMarkdown("[pr](https://example.com/1)")).toContain('target="_blank"');
  });
});

describe("a picture in a text", () => {
  it("is a link where the page may not load it, and never one inside another", () => {
    expect(renderMarkdown("![the tab](https://x.io/a.png)")).toContain('<a href="https://x.io/a.png" target="_blank" rel="noopener noreferrer">Image: the tab</a>');
    expect(renderMarkdown("[![logo](https://x.io/a.png)](https://x.io)").match(/<a /g)).toHaveLength(1);
    expect(renderMarkdown("![](shots/a.png)")).toBe("<p>Image: a.png</p>\n");
    expect(renderMarkdown('![<b>"](https://x.io/a.png)')).not.toContain("<b>");
    expect(renderMarkdown("![dot](data:image/png;base64,AAAA)")).toContain("<img");
  });
});

describe("inlineImages", () => {
  it("rewrites relative sources only, and drops scripts", async () => {
    const asked: string[] = [];
    const out = await inlineImages(
      '<img src="shots/a.png"><img src="./b.png?x=1"><img src="https://x.test/c.png"><img src="data:image/png;base64,AA=="><script>1</script>',
      async (n) => {
        asked.push(n);
        return `data:image/png;base64,${n}`;
      },
    );
    expect(asked.sort()).toEqual(["b.png", "shots/a.png"]);
    expect(out).toContain('src="https://x.test/c.png"');
    expect(out).not.toContain("<script>");
  });

  it("reads a few images at a time and drops a source it cannot inline", async () => {
    let active = 0;
    let peak = 0;
    const html = Array.from({ length: 10 }, (_, i) => `<img src="s${i}.png">`).join("");
    const out = await inlineImages(
      html,
      async (n) => {
        active++;
        peak = Math.max(peak, active);
        await new Promise((r) => setTimeout(r, 5));
        active--;
        return n === "s3.png" ? null : `data:image/png;base64,${n}`;
      },
      4,
    );
    expect(peak).toBe(4);
    expect(out).not.toContain('src="s3.png"');
    expect(out).toContain('alt="image not shown"');
  });

  it("names sources inside the demo directory", () => {
    expect(normalize("../../etc/passwd")).toBe("etc/passwd");
    expect(normalize("shots/./a%20b.png")).toBe("shots/a b.png");
    expect(isRelative("/abs.png")).toBe(false);
    expect(isRelative("blob:x")).toBe(false);
    expect(isRelative("a.png")).toBe(true);
  });
});

describe("projectLabel", () => {
  it("names a worktree by its main checkout", () => {
    expect(projectLabel("/code/f10.FT-536-build-a-client")).toBe("f10");
    expect(projectLabel("/code/widgets")).toBe("widgets");
  });
});

describe("sameProject", () => {
  it.each([
    ["github.com/acme/widgets", "github.com/acme/widgets", true],
    ["github.com/acme/widgets", "github.com/north/widgets", false],
    ["/code/widgets", "/code/widgets.FT-2-slug", true],
    ["/code/widgets", "/code/widgets.FT-2+FT-3-slug", true],
    ["/code/widgets", "/old/widgets", false],
    ["/code/widgets", "/code/widgets/", true],
    ["/code/socket.io", "/code/socket.io-client", false],
    ["github.com/acme/widgets", "/code/widgets", true],
    ["github.com/acme/widgets", "/code/widgets.FT-2-slug", true],
    ["github.com/acme/widgets", "/code/gadgets", false],
    ["widgets", "github.com/acme/widgets", true],
    ["", "", false],
    ["", "/code/widgets", false],
  ])("%s and %s: %s", (a, b, same) => {
    expect(sameProject(a, b)).toBe(same);
    expect(sameProject(b, a)).toBe(same);
  });

  it("finds a worktree's main checkout, and leaves a dot in a name alone", () => {
    expect(mainOf("/code/socket.io.FT-2-slug")).toBe("/code/socket.io");
    expect(mainOf("/code/socket.io")).toBe("/code/socket.io");
  });
});

describe("a link in the page", () => {
  const click = (to: string) => {
    const a = Object.assign(document.createElement("a"), { href: to });
    document.body.append(a);
    const e = new MouseEvent("click", { bubbles: true, cancelable: true });
    a.addEventListener("click", onLink);
    a.dispatchEvent(e);
    a.remove();
    return e.defaultPrevented;
  };

  it("is left to the browser within the page that is up, and opened by the app elsewhere", () => {
    navigate("/now?p=a");
    expect(click("/now?p=a#day-task-FT-2")).toBe(false);
    // the browser says it moved, and no typed text is lost by that
    const asked = vi.fn(() => false);
    guardMoves(asked);
    dispatchEvent(new PopStateEvent("popstate"));
    expect(asked).not.toHaveBeenCalled();
    guardMoves(() => true);
    // what lies over the page is closed first, though Back stays within the page
    const over = vi.fn(() => true);
    onBack(over);
    dispatchEvent(new PopStateEvent("popstate"));
    expect(over).toHaveBeenCalledTimes(1);
    expect(location.pathname + location.search).toBe("/now?p=a");
    onBack(() => false);
    expect(click("/task?p=a&t=FT-2")).toBe(true);
    expect(route.value.path).toBe("/task");
    expect(click("/now?p=a#day-task-FT-2")).toBe(true);
    expect(route.value.path).toBe("/now");
  });
});

describe("the address Now had as Today", () => {
  it.each([
    ["/day", "/now"],
    ["/day?p=a&builtin=1#day-task-FT-2", "/now?p=a&builtin=1#day-task-FT-2"],
    ["/day?p=a&d=2026-12-28", "/finished?p=a&d=2026-12-28"],
  ])("%s leads to %s, and Back does not come to it again", (old, now) => {
    navigate("/inbox?p=a");
    const entries = history.length;
    navigate(old);
    expect(location.pathname + location.search + location.hash).toBe(now);
    expect(route.value.path).toBe(new URL(now, location.origin).pathname);
    expect(history.length).toBe(entries + 1);
  });
});
