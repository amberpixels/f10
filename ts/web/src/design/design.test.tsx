import { create } from "@bufbuild/protobuf";
import { PropertySymbol } from "happy-dom";
import { existsSync, readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { EventSchema } from "../../../gen/f10/v1/events_pb";
import { P } from "../api";
import * as kit from "../kit";
import { mount, settled, unmountAll } from "../kit/testing";
import { navigate, rename, route } from "../router";
import { caller } from "../session";
import { onEvent, project } from "../store";
import { Bare, Content, onClick, Stylebook } from "./App";
import { addressOf, viewOf } from "./address";
import { samples } from "./daemon";
import { inert } from "./inert";
import { find, sections } from "./pages";
import { linked } from "./pages/start";
import { pinStates } from "./pinned";
import * as s from "./samples";
import { sourceOf } from "./texts";
import { colours, pageOf, tokensOf } from "./tokens";
import type { Page } from "./types";

const DESIGN = join(import.meta.dirname, "../../../../docs/design-system");
const src = (file: string) => readFileSync(join(import.meta.dirname, "..", file), "utf8");
const pages = sections.flatMap((sec) => sec.pages.map((page) => ({ at: `${sec.slug}/${page.slug}`, page })));
const connected = PropertySymbol.connectedToDocument as unknown as string;
const plain = { page: "", theme: "" as const, phone: false, sample: "", at: "", bare: false };
const view = (over: Partial<ReturnType<typeof viewOf>>) => ({ ...plain, ...over });

beforeEach(() => {
  history.replaceState(null, "", "/design");
  // no frame loads under test, and its attributes say all there is to check
  vi.spyOn(HTMLIFrameElement.prototype as unknown as { [connected]: () => void }, connected).mockImplementation(() => {});
});

afterEach(() => {
  unmountAll();
  vi.restoreAllMocks();
});

describe("the list of pages", () => {
  it("has a page for every component the kit exports", () => {
    const shown = pages.flatMap(({ page }) => page.kit ?? []);
    const parts = Object.keys(kit).filter((name) => /^[A-Z]/.test(name));
    expect(parts.length).toBeGreaterThan(20);
    // a new part of the kit gets a page in design/pages/controls.tsx
    expect(parts.filter((name) => !shown.includes(name))).toEqual([]);
  });

  it("shows every text of the design system, and finds each it names", () => {
    const dir = join(DESIGN, "components");
    const written = readdirSync(dir).filter((name) => existsSync(join(dir, name, "README.md")));
    const named = pages.flatMap(({ page }) => (page.text ? [page.text] : []));
    expect(written.filter((name) => !named.includes(name)), "texts with no page").toEqual([]);
    expect(named.filter((name) => !written.includes(name)), "missing docs/design-system/components/<name>/README.md").toEqual([]);
  });

  it("gives each page an address of its own", () => {
    expect(new Set(pages.map((p) => p.at)).size).toBe(pages.length);
    for (const { at, page } of pages) expect(find(at)).toBe(page);
    expect(find("")).toBe(pages[0].page);
    expect(find("controls/nothing")).toBeUndefined();
    expect(find("controls/button/more")).toBeUndefined();
  });

  it.each(pages.filter((p) => p.page.file).map((p) => [p.at, p.page] as const))("knows the sheets and the code of %s", (_at, page: Page) => {
    const dir = page.file!.split("/")[0];
    const own = [...src(page.file!).matchAll(/^import "(\.[^"]*\.css)";/gm)].map((m) => join(dir, m[1]));
    expect(own.filter((sheet) => !page.sheets?.includes(sheet)), "sheets its file imports and the page does not name").toEqual([]);
    for (const sheet of page.sheets ?? []) expect(existsSync(join(import.meta.dirname, "..", sheet)), sheet).toBe(true);
    for (const name of Object.keys(page.use ?? {})) expect(sourceOf(name), name).toContain("<");
  });

  it("links a concept to the page of what draws it", () => {
    expect(linked()).toMatch(/\| Move \|.*\| \[Mover\]\(\/design\/parts\/mover\) \|/);
    expect(linked()).toMatch(/\[MergeRail\]\(\/design\/widgets\/merge-rail\), \[DayBlocks\]/);
  });
});

describe("every page", () => {
  let said: ReturnType<typeof vi.spyOn>[];
  beforeEach(() => {
    said = [vi.spyOn(console, "error"), vi.spyOn(console, "warn")];
    vi.stubGlobal("fetch", vi.fn(() => Promise.reject(new Error("a sample called the network"))));
  });
  afterEach(() => vi.unstubAllGlobals());

  it.each(pages.map((p) => [p.at, p.page] as const))("%s opens by its address in both themes", async (at, page) => {
    samples();
    for (const theme of ["light", "dark"] as const) {
      navigate(addressOf(view({ page: at, theme })));
      mount(<Stylebook />);
      await settled(20);
      expect(document.documentElement.dataset.theme).toBe(theme);
      expect(document.querySelector("h1")?.textContent).toBe(page.title);
      expect(document.querySelector(".d-nav a[aria-current]")?.textContent).toBe(page.title);
      expect(document.querySelector(".d-content")!.textContent!.length + document.querySelectorAll("iframe").length).toBeGreaterThan(0);
      unmountAll();
    }
    for (const spy of said) expect(spy.mock.calls).toEqual([]);
    expect(fetch).not.toHaveBeenCalled();
  });

  it("says that an address has none", async () => {
    navigate("/design/controls/nothing");
    mount(<Stylebook />);
    await settled(20);
    expect(document.querySelector("h1")?.textContent).toBe("No such page");
    expect(document.querySelectorAll(".d-nav a").length).toBe(pages.length);
  });
});

describe("the stylebook", () => {
  const link = (href: string, own?: string, app = false) => {
    const a = Object.assign(document.createElement("a"), { href });
    if (own) a.dataset.own = own;
    document.body.append(a);
    const e = new MouseEvent("click", { bubbles: true, cancelable: true });
    a.addEventListener("click", (x) => onClick(x, app));
    a.dispatchEvent(e);
    a.remove();
    return e.defaultPrevented;
  };

  it("keeps the theme and the width from page to page, and drops the sample", () => {
    navigate(addressOf(view({ page: "screens/today", theme: "both", phone: true, sample: "Empty" })));
    expect(link("/design/controls/button")).toBe(true);
    expect(viewOf(route.value)).toEqual(view({ page: "controls/button", theme: "both", phone: true }));
    expect(link("/design/foundations/colour?at=accent")).toBe(true);
    expect(viewOf(route.value).at).toBe("accent");
  });

  it("follows no link of a sample", () => {
    navigate("/design/parts/task-link");
    expect(link("/task?p=x&t=HB-1")).toBe(true);
    expect(link("https://github.com/acme/harbor/pull/1")).toBe(true);
    expect(location.pathname).toBe("/design/parts/task-link");
  });

  it("loads the dashboard anew on the way back, and the stylebook on the way in", () => {
    history.replaceState(null, "", "/");
    const load = vi.spyOn(location, "assign").mockImplementation(() => {});
    navigate("/design/controls/button");
    expect(load).toHaveBeenCalledWith("/design/controls/button");
    load.mockClear();
    history.replaceState(null, "", "/design/controls/button");
    navigate("/design/controls/select");
    expect(load).not.toHaveBeenCalled();
    navigate("/");
    expect(load).toHaveBeenCalledWith("/");
  });

  it("shows a frame per theme, and one at a phone's width", async () => {
    navigate(addressOf(view({ page: "controls/button", theme: "both", phone: true })));
    mount(<Stylebook />);
    await settled(20);
    const frames = [...document.querySelectorAll("iframe")].map((f) => new URL(f.src).search);
    expect(frames).toEqual(["?theme=light&bare=1", "?theme=dark&bare=1"]);
    expect(document.querySelector(".d-frames.phone")).not.toBeNull();
  });

  it("moves the page around a frame for a link in it, in the view that page has", async () => {
    const asked = vi.spyOn(parent, "postMessage").mockImplementation(() => {});
    navigate(addressOf(view({ page: "controls/button", theme: "dark", bare: true })));
    expect(link("/design/foundations/colour?at=accent")).toBe(true);
    expect(asked).toHaveBeenCalledWith({ design: "/design/foundations/colour?at=accent" }, location.origin);

    navigate(addressOf(view({ page: "controls/button", theme: "both", phone: true })));
    mount(<Stylebook />);
    await settled(20);
    dispatchEvent(new MessageEvent("message", { origin: location.origin, data: { design: "/design/foundations/colour?at=accent" } }));
    expect(viewOf(route.value)).toEqual(view({ page: "foundations/colour", theme: "both", phone: true, at: "accent" }));
    dispatchEvent(new MessageEvent("message", { origin: "https://elsewhere.example", data: { design: "/design/controls/menu" } }));
    expect(viewOf(route.value).page).toBe("foundations/colour");
  });

  it("moves the page around a sample app too, whose route is its own", async () => {
    const asked = vi.spyOn(parent, "postMessage").mockImplementation(() => {});
    history.replaceState(null, "", "/design/screens/agents?sample=Full&bare=1");
    rename("/agents?p=x");
    history.replaceState(null, "", "/design/screens/agents?sample=Full&bare=1");
    expect(link("/design", undefined, true)).toBe(true);
    expect(asked).toHaveBeenCalledWith({ design: "/design" }, location.origin);
    expect(route.value.path).toBe("/agents");
  });

  it("draws the one sample that fills a frame", async () => {
    samples("read-only");
    mount(<Bare view={view({ page: "frame/key-bar", theme: "dark", sample: "Read-only", bare: true })} />);
    await settled(20);
    expect(document.querySelector(".f-keys")!.textContent).not.toContain("New task");
    expect(document.querySelector(".d-content")).toBeNull();
  });
});

describe("the tokens", () => {
  it("come from the design's file and the base sheet, each with a page and a role", () => {
    const file = JSON.parse(readFileSync(join(DESIGN, "tokens.json"), "utf8")) as { color: { tokens: { name: string }[] } };
    expect(colours.map((t) => t.name)).toEqual([...file.color.tokens.map((t) => t.name), "paper", "veil"]);
    for (const t of colours) expect(t.role, t.name).not.toBe("");
    expect(pageOf("space-3")).toBe("spacing");
    expect(pageOf("shadow-key")).toBe("shape");
    expect(pageOf("w")).toBe("");
  });

  it("are read off a part's sheets", () => {
    const read = tokensOf(["kit/button.css"]);
    expect(read).toContain("accent");
    expect(read).toContain("shadow-key");
    for (const t of read) expect(pageOf(t), t).not.toBe("");
  });

  it("leaves no part with a sheet and no token", () => {
    for (const { at, page } of pages) if (page.sheets && page.title !== "Icons and marks") expect(tokensOf(page.sheets).length, at).toBeGreaterThan(0);
  });
});

describe("a state shown at rest", () => {
  it("is each rule of the state beside itself, inside a width's rules too", () => {
    const el = document.createElement("style");
    el.textContent = `.a:hover:not(:disabled) { color: red } .a:focus-visible { color: blue } .a:focus { color: green } @media (max-width: 600px) { .a:active { color: pink } }`;
    document.head.append(el);
    const sheet = el.sheet!;
    pinStates([sheet]);
    const names = [...sheet.cssRules].map((r) => (r as CSSStyleRule).selectorText ?? [...(r as CSSMediaRule).cssRules].map((x) => (x as CSSStyleRule).selectorText));
    expect(names).toEqual([".a:hover:not(:disabled)", '.a[data-as~="hover"]:not(:disabled)', ".a:focus-visible", '.a[data-as~="focus"]', ".a:focus", [".a:active", '.a[data-as~="pressed"]']]);
    el.remove();
  });
});

describe("the samples", () => {
  it("touch neither the browser's storage nor its notifications", async () => {
    const real = { local: vi.fn(), session: vi.fn(), ask: vi.fn(), show: vi.fn() };
    const store = (set: () => void) => ({ getItem: () => null, setItem: set, removeItem: set });
    class Notification {
      static permission = "granted";
      static requestPermission = real.ask;
      constructor() {
        real.show();
      }
    }
    vi.stubGlobal("localStorage", store(real.local));
    vi.stubGlobal("sessionStorage", store(real.session));
    vi.stubGlobal("Notification", Notification);
    const was = Object.fromEntries(["localStorage", "sessionStorage", "Notification"].map((k) => [k, Object.getOwnPropertyDescriptor(window, k)!]));
    try {
      inert();
      samples();
      localStorage.setItem("a", "1");
      expect(localStorage.getItem("a")).toBe("1");
      onEvent(create(EventSchema, { kind: "ask_raised", payload: { case: "askRaised", value: { ask: s.ask } } }));
      const { enableNotifications, notifyState } = await import("../notify");
      await enableNotifications();
      expect(notifyState.value).toBe("default");
      await settled(20);
      for (const [name, f] of Object.entries(real)) expect(f, name).not.toHaveBeenCalled();
    } finally {
      for (const [k, d] of Object.entries(was)) Object.defineProperty(window, k, d);
      vi.unstubAllGlobals();
    }
  });

  it("are of a project and a caller of their own", () => {
    samples("read-only");
    expect(project.value).toBe(s.P);
    expect(caller.value?.local).toBe(false);
    expect(caller.value?.procedures).not.toContain(P.start);
  });

  it("draw a part's page with nothing left out", async () => {
    samples();
    mount(<Content page={find("parts/task-row")!} view={view({ page: "parts/task-row" })} />);
    await settled(20);
    expect([...document.querySelectorAll("[data-sample]")].map((x) => x.getAttribute("data-sample"))).toEqual(["In use", ...find("parts/task-row")!.samples!.map((x) => x.name)]);
    expect(document.querySelector(".d-code")!.textContent).toContain('<TaskRow item={s.items[0]}');
  });
});
