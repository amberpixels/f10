import { readFileSync } from "node:fs";
import { resolve } from "node:path";

import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { render } from "preact";
import { afterEach, describe, expect, it, vi } from "vitest";

import { BoardSchema, BoardTaskSchema, BundleMemberSchema, PrRefSchema, ProgressSchema, RowSchema, SignOffSchema } from "../../../gen/f10/v1/board_pb";
import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import { DayCandidateSchema, DayMovedSchema, DayOutSchema, DaySchema, DayTaskSchema, DayTaskState, type Day } from "../../../gen/f10/v1/day_pb";
import { DayGroupSchema, DayWindowSchema } from "../../../gen/f10/v1/events_pb";
import {
  DashboardPageSchema,
  DashboardSchema,
  DashboardThemeSchema,
  KnownProjectSchema,
  type Dashboard,
} from "../../../gen/f10/v1/projects_pb";
import { TaskRefSchema } from "../../../gen/f10/v1/tasks_pb";
import { P as procs } from "../api";
import { build, contentHeight, Refused, start, type Runner } from "../frame/page";
import { navigate, route } from "../router";
import { scheme } from "../scheme";
import { caller } from "../session";
import { keysNow } from "../shell/keys";
import { api, projects, runs, setProject } from "../store";
import { DayBody, DayView } from "../views/Day";
import { CandidatesView } from "../views/Candidates";
import { HomeList } from "../views/Home";
import { contrast } from "./contrast";
import { blocksOf, dashboard, type ReadFile } from "./dashboard";
import { dayCall, DAY_ACTIONS, type DayCall } from "./dayActions";
import { dayData } from "./dayData";
import { DayTemplate, loadTemplate, Mismatch, READY_MS, type Link } from "./host";
import { cssRefs, cssWith, FRAME_PATH, normalize, type FromFrame, type ToFrame } from "./protocol";
import { applyColors, drawn, fillIn, logo, Theme } from "./theme";

const P = "github.com/acme/widgets";

// the example in the docs is the template these tests run
const EXAMPLE = resolve(__dirname, "../../../../docs/examples/dashboard") + "/";
const TYPES: Record<string, string> = {
  html: "text/html; charset=utf-8",
  js: "text/javascript; charset=utf-8",
  css: "text/css; charset=utf-8",
  svg: "image/svg+xml",
};

/** example reads the example's files, with over laid on top; a null entry is a missing file. */
function example(over: Record<string, string | null> = {}): ReadFile & { asked: string[] } {
  const asked: string[] = [];
  const read = async (name: string) => {
    asked.push(name);
    if (over[name] === null) throw new Error(`the project's dashboard has no file named "${name}"`);
    const bytes = name in over ? new TextEncoder().encode(over[name]!) : new Uint8Array(readFileSync(EXAMPLE + name));
    return { type: TYPES[name.split(".").pop() ?? ""] ?? "application/octet-stream", bytes };
  };
  return Object.assign(read, { asked });
}

const roots: Element[] = [];

function mount(node: preact.ComponentChild) {
  const root = document.createElement("div");
  document.body.append(root);
  render(node, root);
  roots.push(root);
  return root;
}

const tick = () => new Promise((r) => setTimeout(r));
const settle = async () => {
  for (let i = 0; i < 6; i++) await tick();
};

const ref = (id: string, title = "") => create(TaskRefSchema, { id, title });
const seven = new Date(Date.UTC(2026, 11, 29, 5, 0));

const task = (id: string, title: string, o: MessageInitShape<typeof DayTaskSchema> = {}) =>
  create(DayTaskSchema, { task: ref(id, title), group: "merge now", state: DayTaskState.PLANNED, ...o });

const day = (o: MessageInitShape<typeof DaySchema> = {}): Day =>
  create(DaySchema, {
    date: "2026-12-29",
    zone: "Europe/Berlin",
    saved: true,
    editable: true,
    next: "FT-2",
    groups: [create(DayGroupSchema, { name: "merge now", reason: "green" }), create(DayGroupSchema, { name: "waiting" })],
    tasks: [
      task("FT-1", "Load the board at once", {
        state: DayTaskState.FINISHED,
        landedAt: timestampFromDate(seven),
        additions: 40,
        deletions: 2,
      }),
      task("FT-2", "Three quick repairs", {
        note: "touches billing",
        after: [ref("FT-1", "Load the board at once")],
        window: create(DayWindowSchema, { end: timestampFromDate(seven), zone: "Europe/Berlin" }),
        pr: create(PrRefSchema, {
          number: 32,
          title: "Repair three things",
          url: "https://example.com/pull/32",
          state: "open",
          checks: "green",
        }),
        yours: ["note"],
        stage: "in review",
      }),
      task("FT-3", "A home page per project", { group: "waiting" }),
    ],
    moved: [create(DayMovedSchema, { task: ref("FT-5", "Split the store"), to: "2026-12-30", reason: "deploy alone" })],
    leftOut: [create(DayOutSchema, { task: ref("FT-6", "Rename the flag"), reason: "checks red" })],
    ...o,
  });

const dash = (
  o: {
    theme?: MessageInitShape<typeof DashboardThemeSchema>;
    day?: string[];
    home?: string[];
    template?: string;
    problems?: string[];
  } = {},
): Dashboard =>
  create(DashboardSchema, {
    theme: create(DashboardThemeSchema, o.theme ?? {}),
    pages: [
      create(DashboardPageSchema, { name: "home", blocks: o.home ?? ["mine", "others"] }),
      create(DashboardPageSchema, { name: "day", blocks: o.day ?? ["timeline", "cards", "moved", "candidates"], template: o.template ?? "" }),
    ],
    problems: o.problems ?? [],
  });

/** fakeLink stands in for the frame's end of the channel. */
function fakeLink() {
  const sent: ToFrame[] = [];
  let receive: (m: FromFrame) => void = () => {};
  let left = () => {};
  let closed = false;
  const link: Link = (_frame, r, l) => {
    receive = r;
    left = l;
    return { post: (m) => sent.push(m), close: () => (closed = true) };
  };
  return {
    link,
    sent,
    say: (m: FromFrame) => receive(m),
    leave: () => left(),
    of: <K extends ToFrame["kind"]>(kind: K) => sent.filter((m) => m.kind === kind) as Extract<ToFrame, { kind: K }>[],
    get closed() {
      return closed;
    },
  };
}

afterEach(() => {
  for (const r of roots.splice(0)) render(null, r);
  vi.restoreAllMocks();
  vi.useRealTimers();
  document.body.innerHTML = "";
  document.head.innerHTML = "";
  document.documentElement.removeAttribute("style");
  caller.value = null;
  dashboard.value = null;
  runs.value = null;
  projects.value = [];
  logo.value = "";
  scheme.value = "light";
  navigate("/");
});

describe("a template's file names", () => {
  it("stay inside the dashboard directory", () => {
    expect(normalize("lib/el.js")).toBe("lib/el.js");
    expect(normalize("./a/../b.js?v=1#x")).toBe("b.js");
    expect(normalize("../lib/el.js", "pages/day")).toBe("pages/lib/el.js");
    expect(normalize("../../etc/passwd")).toBe("");
    expect(normalize("%2e%2e/%2e%2e/x")).toBe("");
  });

  it("are found in a stylesheet and rewritten there", () => {
    const css = `a{background:url(img/a.png)} b{src:url("../f.woff2")} c{background:url(https://x/y.png)} d{background:url(data:image/png;base64,AA)}`;
    expect(cssRefs(css, "css")).toEqual(["css/img/a.png", "f.woff2"]);
    expect(cssWith(css, "css", (n) => (n === "f.woff2" ? "blob:1" : undefined))).toBe(
      `a{background:url(img/a.png)} b{src:url("blob:1")} c{background:url(https://x/y.png)} d{background:url(data:image/png;base64,AA)}`,
    );
  });
});

describe("the Day's data for a template", () => {
  it("is version 1, field by field", () => {
    // this object is the published shape: a change here is a new version
    expect(dayData(P, day(), ["reorder"])).toEqual({
      version: 1,
      project: P,
      date: "2026-12-29",
      zone: "Europe/Berlin",
      saved: true,
      editable: true,
      groups: [
        { name: "merge now", reason: "green" },
        { name: "waiting", reason: "" },
      ],
      tasks: [
        {
          id: "FT-1",
          title: "Load the board at once",
          url: "",
          pr: null,
          group: "merge now",
          note: "",
          after: [],
          window: null,
          additions: 40,
          deletions: 2,
          state: "finished",
          landedAt: "2026-12-29T05:00:00.000Z",
          carried: null,
          yours: [],
          stage: "",
          next: "",
          must: false,
          alone: false,
          noteOutdated: false,
          takenOver: false,
          progress: null,
          members: [],
        },
        {
          id: "FT-2",
          title: "Three quick repairs",
          url: "",
          pr: { number: 32, title: "Repair three things", url: "https://example.com/pull/32", state: "open", checks: "green" },
          group: "merge now",
          note: "touches billing",
          after: [{ id: "FT-1", title: "Load the board at once" }],
          window: { start: null, end: "2026-12-29T05:00:00.000Z", zone: "Europe/Berlin" },
          additions: 0,
          deletions: 0,
          state: "planned",
          landedAt: null,
          carried: null,
          yours: ["note"],
          stage: "in review",
          next: "",
          must: false,
          alone: false,
          noteOutdated: false,
          takenOver: false,
          progress: null,
          members: [],
        },
        {
          id: "FT-3",
          title: "A home page per project",
          url: "",
          pr: null,
          group: "waiting",
          note: "",
          after: [],
          window: null,
          additions: 0,
          deletions: 0,
          state: "planned",
          landedAt: null,
          carried: null,
          yours: [],
          stage: "",
          next: "",
          must: false,
          alone: false,
          noteOutdated: false,
          takenOver: false,
          progress: null,
          members: [],
        },
      ],
      leftOut: [{ id: "FT-6", title: "Rename the flag", reason: "checks red", yours: false }],
      candidates: [],
      candidatesMore: 0,
      handOrder: false,
      moved: [{ id: "FT-5", title: "Split the store", to: "2026-12-30", reason: "deploy alone", window: null, stage: "", next: "" }],
      next: "FT-2",
      checkedAt: null,
      checkError: "",
      earlier: "",
      later: "",
      actions: ["reorder"],
    });
  });

  it("gives a bundle's members, each with its own bar, request and sign-off", () => {
    const d = day();
    d.tasks[0].members = [
      create(BundleMemberSchema, { task: create(TaskRefSchema, { id: "FT-1", title: "The lead" }), progress: create(ProgressSchema, { step: "ready" }) }),
      create(BundleMemberSchema, {
        task: create(TaskRefSchema, { id: "FT-9", title: "Merged in", url: "https://example.com/issues/9" }),
        pr: create(PrRefSchema, { number: 61, url: "https://example.com/pull/61" }),
        signOff: create(SignOffSchema, { who: "Bo", viewer: true }),
      }),
    ];

    const [lead, member] = dayData(P, d, []).tasks[0].members;
    expect(lead).toMatchObject({ id: "FT-1", title: "The lead", pr: null, signOff: null });
    expect(lead.progress?.step).toBe("ready");
    expect(member).toEqual({
      id: "FT-9",
      title: "Merged in",
      url: "https://example.com/issues/9",
      pr: { number: 61, url: "https://example.com/pull/61" },
      progress: null,
      signOff: { who: "Bo", given: false, you: true },
    });
  });

  it("is plain data that crosses to the frame", () => {
    const data = dayData(P, day(), [...DAY_ACTIONS]);
    expect(structuredClone(data)).toEqual(data);
    expect(JSON.parse(JSON.stringify(data))).toEqual(data);
  });
});

describe("a template's actions", () => {
  it("are the Day's own changes, each read into one call", () => {
    expect(dayCall("reorder", { tasks: ["FT-2", "FT-1"] })).toEqual({
      kind: "edit",
      task: "",
      change: { case: "order", value: { tasks: ["FT-2", "FT-1"] } },
    });
    expect(dayCall("group", { task: "FT-2", group: " waiting " })).toEqual({
      kind: "edit",
      task: "FT-2",
      change: { case: "group", value: "waiting" },
    });
    expect(dayCall("note", { task: "FT-2", note: "" })).toEqual({ kind: "edit", task: "FT-2", change: { case: "note", value: "" } });
    expect(dayCall("after", { task: "FT-2", after: ["FT-1"] })).toEqual({
      kind: "edit",
      task: "FT-2",
      change: { case: "after", value: { tasks: ["FT-1"] } },
    });
    expect(dayCall("add", { task: "FT-9" })).toEqual({ kind: "edit", task: "FT-9", change: { case: "added", value: { task: "FT-9" } } });
    expect(dayCall("remove", { task: "FT-2" })).toEqual({ kind: "edit", task: "FT-2", change: { case: "removed", value: "" } });
    expect(dayCall("move", { task: "FT-2", reason: "users are on", landBy: "07:00" })).toEqual({
      kind: "move",
      task: "FT-2",
      reason: "users are on",
      from: "",
      before: "07:00",
    });
    const w = dayCall("window", { task: "FT-2", end: "2026-12-29T05:00:00Z", zone: "Europe/Berlin" });
    expect(w).toMatchObject({ kind: "edit", task: "FT-2", change: { case: "window", value: { start: undefined, zone: "Europe/Berlin" } } });
    // no start and no end clears the window
    expect(dayCall("window", { task: "FT-2" })).toMatchObject({ change: { case: "window", value: { start: undefined, end: undefined } } });
  });

  it("refuse a name outside the table, and nothing beyond the Day is in it", () => {
    for (const name of ["finish", "start", "steer", "answer", "propose", "sendText", "constructor", "__proto__", ""]) {
      expect(dayCall(name, { task: "FT-2" })).toBeTypeOf("string");
    }
    expect([...DAY_ACTIONS].sort()).toEqual(["add", "after", "group", "move", "note", "remove", "reorder", "window"]);
  });

  it("refuse arguments of another shape", () => {
    const bad: [string, unknown][] = [
      ["reorder", { tasks: [] }],
      ["reorder", { tasks: ["FT-1", 2] }],
      ["reorder", "FT-1"],
      ["group", { task: "FT-2" }],
      ["group", { group: "x" }],
      ["note", { task: "FT-2", note: 5 }],
      ["after", { task: "FT-2", after: "FT-1" }],
      ["window", { task: "FT-2", end: "tomorrow" }],
      ["window", { task: "FT-2", end: 5 }],
      ["add", {}],
      ["add", null],
      ["remove", { reason: "x" }],
      ["remove", { task: "FT-2", reason: {} }],
      ["move", { task: "FT-2", landBy: "7am" }],
      ["move", { task: "FT-2", notBefore: "25:00" }],
      ["move", { task: { id: "FT-2" } }],
    ];
    for (const [name, args] of bad) expect(dayCall(name, args), `${name} ${JSON.stringify(args)}`).toBeTypeOf("string");
  });
});

describe("loading a template", () => {
  it("reads the page and every file it names", async () => {
    const read = example();
    const b = await loadTemplate("day.html", read);
    expect(b.version).toBe(1);
    expect(b.base).toBe("");
    expect(Object.keys(b.files).sort()).toEqual(["day.css", "day.js", "lib/el.js"]);
    expect(read.asked[0]).toBe("day.html");
  });

  it("reads what a stylesheet names, from the stylesheet's own directory", async () => {
    const read = example({
      "pages/day.html": `<meta name="f10-data" content="1"><link rel="stylesheet" href="../css/day.css"><img src="shot.png">`,
      "css/day.css": `body{background:url(img/bg.svg)} @font-face{src:url("../fonts/a.svg")}`,
      "css/img/bg.svg": "<svg/>",
      "fonts/a.svg": "<svg/>",
      "pages/shot.png": "png",
    });
    const b = await loadTemplate("pages/day.html", read);
    expect(b.base).toBe("pages");
    expect(Object.keys(b.files).sort()).toEqual(["css/day.css", "css/img/bg.svg", "fonts/a.svg", "pages/shot.png"]);
  });

  it("says which version the template reads when this client cannot give it", async () => {
    const none = loadTemplate("day.html", example({ "day.html": "<p>no version</p>" }));
    await expect(none).rejects.toBeInstanceOf(Mismatch);
    await expect(none).rejects.toThrow("does not say which version");
    const newer = loadTemplate("day.html", example({ "day.html": `<meta name="f10-data" content="7"><p>x</p>` }));
    await expect(newer).rejects.toBeInstanceOf(Mismatch);
    await expect(newer).rejects.toThrow("reads version 7 of the data, and this dashboard gives version 1");
  });

  it("fails with the name of a file that is missing or outside the directory", async () => {
    await expect(loadTemplate("day.html", example({ "lib/el.js": null }))).rejects.toThrow('no file named "lib/el.js"');
    const out = example({ "day.html": `<meta name="f10-data" content="1"><script src="../../secret.js"></script>` });
    await expect(loadTemplate("day.html", out)).rejects.toThrow("../../secret.js leads outside the dashboard directory");
    expect(out.asked).toEqual(["day.html"]);
  });
});

describe("the frame", () => {
  /** runHere runs a script as the frame would, in this window. */
  const order: string[] = [];
  const runHere: Runner = async (_doc, name, file) => {
    order.push(name);
    new Function(new TextDecoder().decode(file.bytes))();
  };

  async function boot(read: ReadFile, data: unknown, run: Runner = runHere) {
    order.length = 0;
    const out: FromFrame[] = [];
    const b = await loadTemplate("day.html", read);
    const receive = start(window, (m) => out.push(m), run);
    await receive({
      kind: "init",
      version: b.version,
      html: b.html,
      base: b.base,
      files: b.files,
      theme: { colors: { accent: "#0b5cad" }, scheme: "light" },
      data,
    });
    return {
      out,
      receive,
      f10: (window as unknown as { f10: { act: (n: string, a?: unknown) => Promise<void>; data: unknown; version: number } }).f10,
    };
  }

  it("draws the example: its styles, its body, then its scripts in document order", async () => {
    const { out, f10 } = await boot(example(), dayData(P, day(), [...DAY_ACTIONS]));
    expect(out.filter((m) => m.kind === "error")).toEqual([]);
    expect(out.at(-1)).toEqual({ kind: "ready" });
    expect(order).toEqual(["lib/el.js", "day.js"]);
    expect(f10.version).toBe(1);
    expect(document.documentElement.style.getPropertyValue("--accent")).toBe("#0b5cad");
    expect(document.head.querySelector("style")?.textContent).toContain(".lanes");
    expect(document.querySelector("h1")?.textContent).toBe("Today, 2026-12-29");
    expect([...document.querySelectorAll(".lane")].map((l) => l.getAttribute("data-group"))).toEqual(["merge now", "waiting"]);
    expect([...document.querySelectorAll(".task")].map((t) => t.getAttribute("data-task"))).toEqual(["FT-1", "FT-2", "FT-3"]);
    expect(document.querySelector("script")).toBeNull();
  });

  it("asks for a change and for a task's card, and draws each new copy of the data", async () => {
    const { out, receive } = await boot(example(), dayData(P, day(), [...DAY_ACTIONS]));
    (document.querySelector('[data-task="FT-2"] [data-act="later"]') as HTMLElement).click();
    expect(out.at(-1)).toEqual({ kind: "act", id: 1, name: "reorder", args: { tasks: ["FT-1", "FT-3", "FT-2"] } });
    (document.querySelector('[data-task="FT-3"] [data-act="tomorrow"]') as HTMLElement).click();
    expect(out.at(-1)).toMatchObject({ kind: "act", id: 2, name: "move", args: { task: "FT-3" } });
    (document.querySelector('[data-task="FT-2"] .name') as HTMLElement).click();
    expect(out.at(-1)).toEqual({ kind: "open", task: "FT-2" });

    await receive({ kind: "result", id: 2, ok: false, error: "the Day of a past date takes no change" });
    await tick();
    expect(document.getElementById("status")?.textContent).toBe("the Day of a past date takes no change");

    const next = day();
    next.tasks = [next.tasks[1], next.tasks[0], next.tasks[2]];
    await receive({ kind: "data", data: dayData(P, next, [...DAY_ACTIONS]) });
    expect([...document.querySelectorAll(".task")].map((t) => t.getAttribute("data-task"))).toEqual(["FT-2", "FT-1", "FT-3"]);
  });

  it("offers no change to a reader", async () => {
    await boot(example(), dayData(P, day({ editable: false }), []));
    expect(document.querySelectorAll("[data-act]").length).toBe(0);
  });

  it("resolves a change that was made and rejects one that was refused", async () => {
    const { receive, f10 } = await boot(example(), dayData(P, day(), [...DAY_ACTIONS]));
    const made = f10.act("note", { task: "FT-2", note: "x" });
    const refused = f10.act("finish", { task: "FT-2" });
    await receive({ kind: "result", id: 1, ok: true });
    await receive({ kind: "result", id: 2, ok: false, error: '"finish" is not an action a template can take' });
    await expect(made).resolves.toBeUndefined();
    await expect(refused).rejects.toBeInstanceOf(Refused);
    await expect(refused).rejects.toThrow("not an action a template can take");
  });

  it("names an inline script and a module script instead of drawing a dead page", async () => {
    const inline = await boot(example({ "day.html": `<meta name="f10-data" content="1"><p id="x">hi</p><script>alert(1)</script>` }), {});
    expect(inline.out).toEqual([{ kind: "error", message: expect.stringContaining("inline script") }]);
    expect(order).toEqual([]);
    expect(document.getElementById("x")).toBeNull();

    const mod = await boot(example({ "day.html": `<meta name="f10-data" content="1"><script type="module" src="day.js"></script>` }), {});
    expect(mod.out).toEqual([{ kind: "error", message: expect.stringContaining("day.js is a module script") }]);
    expect(order).toEqual([]);
  });

  it("reports a script that throws", async () => {
    const { out } = await boot(example({ "day.js": "undefinedFunction()" }), {});
    expect(out.some((m) => m.kind === "ready")).toBe(false);
    expect(out.at(-1)).toMatchObject({ kind: "error", message: expect.stringContaining("undefinedFunction") });
  });

  it("reports the height of its content, not of its own window", () => {
    const body = { getBoundingClientRect: () => ({ bottom: 99.2 }) };
    const win = { document: { body }, scrollY: 0, getComputedStyle: () => ({ marginBottom: "8px" }) } as unknown as Window;
    // a document is never shorter than its window, so a height read off it could only grow
    expect(contentHeight(win)).toBe(108);
  });

  it("gives an image its file and drops one it was not sent", async () => {
    const doc = document.implementation.createHTMLDocument("");
    await build(
      doc,
      {
        kind: "init",
        version: 1,
        base: "",
        html: `<body class="wide"><img id="a" src="a.svg"><img id="b" src="gone.svg"><img id="c" src="data:image/png;base64,AA"></body>`,
        files: { "a.svg": { type: "image/svg+xml", bytes: new TextEncoder().encode("<svg/>") } },
        theme: { colors: {}, scheme: "light" },
        data: null,
      },
      runHere,
    );
    expect(doc.body.className).toBe("wide");
    expect(doc.getElementById("a")?.getAttribute("src")).toMatch(/^blob:/);
    expect(doc.getElementById("b")?.hasAttribute("src")).toBe(false);
    expect(doc.getElementById("c")?.getAttribute("src")).toBe("data:image/png;base64,AA");
  });
});

describe("the built-in page around a template", () => {
  function host(o: { day?: Day; perform?: ((c: DayCall) => Promise<void>) | null; read?: ReadFile } = {}) {
    const frame = fakeLink();
    const perform = o.perform === null ? undefined : (o.perform ?? vi.fn(async () => {}));
    const view = (d: Day) => (
      <DayTemplate
        project={P}
        template="day.html"
        day={d}
        theme={create(DashboardThemeSchema, { colors: { accent: "#0b5cad" } })}
        read={o.read ?? example()}
        perform={perform}
        builtin={<p id="builtin">the built-in Day</p>}
        builtinHref="/day?builtin=1"
        link={frame.link}
      />
    );
    const root = mount(view(o.day ?? day()));
    return { root, frame, perform, redraw: (d: Day) => render(view(d), root) };
  }

  it("tells the frame when the page is drawn in other colours, and only then", async () => {
    const { frame } = host();
    await settle();
    frame.say({ kind: "ready" });
    await settle();
    expect(frame.of("init")[0].theme.scheme).toBe("light");
    drawn.value++;
    await settle();
    expect(frame.of("theme")).toEqual([]);

    scheme.value = "dark";
    document.documentElement.style.setProperty("--bg", "#282a36");
    drawn.value++;
    await settle();
    expect(frame.of("theme")).toEqual([{ kind: "theme", theme: { scheme: "dark", colors: expect.objectContaining({ bg: "#282a36" }) } }]);
  });

  it("hands the frame the template's files, the colours and the Day", async () => {
    const { root, frame } = host();
    expect(root.textContent).toContain("Loading the project's page");
    await settle();
    const el = root.querySelector("iframe.f-template");
    expect(el?.getAttribute("src")).toBe(FRAME_PATH);
    // beside the daemon's policy on the frame's document, so a document the frame goes to next is held too
    expect(el?.getAttribute("sandbox")).toBe("allow-scripts");
    const [init] = frame.of("init");
    expect(init.version).toBe(1);
    expect(Object.keys(init.files).sort()).toEqual(["day.css", "day.js", "lib/el.js"]);
    expect(init.theme.colors.accent).toBe("#0b5cad");
    expect(init.data).toEqual(dayData(P, day(), [...DAY_ACTIONS]));
    frame.say({ kind: "height", px: 640 });
    frame.say({ kind: "ready" });
    await settle();
    expect(root.textContent).not.toContain("Loading");
    expect((root.querySelector("iframe") as HTMLElement).style.height).toBe("640px");
  });

  it("sends the Day again when it changes", async () => {
    const { frame, redraw } = host();
    await settle();
    frame.say({ kind: "ready" });
    await settle();
    const before = frame.of("data").length;
    redraw(day({ next: "FT-3" }));
    await settle();
    expect(frame.of("data").length).toBe(before + 1);
    expect((frame.of("data").at(-1)!.data as { next: string }).next).toBe("FT-3");
  });

  it("makes a change the template asks for, with nothing of the template's but the change", async () => {
    const { frame, perform } = host();
    await settle();
    frame.say({ kind: "ready" });
    // a project and a date the frame names are not read at all
    frame.say({
      kind: "act",
      id: 4,
      name: "move",
      args: { task: "FT-2", reason: "late", project: "/other", date: "2020-01-01", day: "2020-01-01" },
    });
    await settle();
    expect(perform).toHaveBeenCalledTimes(1);
    expect(perform).toHaveBeenCalledWith({ kind: "move", task: "FT-2", reason: "late", from: "", before: "" });
    expect(frame.of("result")).toEqual([{ kind: "result", id: 4, ok: true, error: undefined }]);
  });

  it("refuses an unknown action and a malformed one without a call, and passes on a refusal", async () => {
    const perform = vi.fn(async () => {
      throw new Error("the Day of a past date takes no change");
    });
    const { frame } = host({ perform });
    await settle();
    frame.say({ kind: "ready" });
    frame.say({ kind: "act", id: 1, name: "finish", args: { task: "FT-2" } });
    frame.say({ kind: "act", id: 2, name: "reorder", args: { tasks: "FT-2" } });
    await settle();
    expect(perform).not.toHaveBeenCalled();
    expect(frame.of("result").map((r) => [r.id, r.ok])).toEqual([
      [1, false],
      [2, false],
    ]);
    frame.say({ kind: "act", id: 3, name: "note", args: { task: "FT-2", note: "x" } });
    await settle();
    expect(frame.of("result").at(-1)).toEqual({ kind: "result", id: 3, ok: false, error: "the Day of a past date takes no change" });
  });

  it("gives a reader the Day with no actions and refuses a change", async () => {
    const { frame } = host({ perform: null });
    await settle();
    expect((frame.of("init")[0].data as { actions: string[] }).actions).toEqual([]);
    frame.say({ kind: "ready" });
    frame.say({ kind: "act", id: 1, name: "note", args: { task: "FT-2", note: "x" } });
    await settle();
    expect(frame.of("result")).toEqual([{ kind: "result", id: 1, ok: false, error: "This Day cannot be changed from here." }]);
  });

  it("opens the card of a task in the Day, and nothing else", async () => {
    const { frame } = host();
    await settle();
    frame.say({ kind: "ready" });
    for (const t of ["FT-99", "https://evil.example/?d=secret", "/task?p=x&t=FT-2", "//evil.example", "", "javascript:alert(1)"]) {
      frame.say({ kind: "open", task: t });
    }
    expect(route.value.path).toBe("/");
    frame.say({ kind: "open", task: "ft-2" });
    expect(route.value.path).toBe("/task");
    expect(route.value.q.get("t")).toBe("FT-2");
    expect(route.value.q.get("p")).toBe(P);
  });

  it("shows a template's error and a way to the built-in page", async () => {
    const { root, frame } = host();
    await settle();
    frame.say({ kind: "error", message: "el is not defined" });
    await settle();
    expect(root.querySelector('[role="alert"]')?.textContent).toContain("el is not defined");
    expect(root.querySelector("a")?.getAttribute("href")).toBe("/day?builtin=1");
    expect(root.querySelector("iframe")).toBeNull();
    expect(frame.closed).toBe(true);
  });

  it("shows the same for a missing file, a frame that left and one that never answers", async () => {
    const missing = host({ read: example({ "day.js": null }) });
    await settle();
    expect(missing.root.querySelector('[role="alert"]')?.textContent).toContain('no file named "day.js"');
    expect(missing.root.querySelector("a")?.getAttribute("href")).toBe("/day?builtin=1");

    const gone = host();
    await settle();
    gone.frame.leave();
    await settle();
    expect(gone.root.querySelector('[role="alert"]')?.textContent).toContain("left its page");

    vi.useFakeTimers();
    const silent = host();
    await vi.advanceTimersByTimeAsync(50);
    expect(silent.root.querySelector("iframe")).not.toBeNull();
    await vi.advanceTimersByTimeAsync(READY_MS);
    expect(silent.root.querySelector('[role="alert"]')?.textContent).toContain("no sign of life");
  });

  it("draws the built-in page under a notice for a template of another version", async () => {
    const { root, frame } = host({ read: example({ "day.html": `<meta name="f10-data" content="2"><p>x</p>` }) });
    await settle();
    expect(root.querySelector('[role="status"]')?.textContent).toContain("reads version 2 of the data");
    expect(root.querySelector("#builtin")).not.toBeNull();
    expect(root.querySelector("iframe")).toBeNull();
    expect(frame.sent).toEqual([]);
  });
});

describe("the Day page with a template", () => {
  const signIn = (procedures: string[]) => {
    caller.value = create(CallerSchema, { token: "phone", procedures });
  };

  it("draws the project's page, saves a move through the Day's own call, and offers the built-in page", async () => {
    signIn([procs.day, procs.editDay, procs.moveTask, procs.dashboard, procs.dashboardFile]);
    dashboard.value = { project: P, value: dash({ template: "day.html" }) };
    vi.spyOn(api.day, "getDay").mockResolvedValue({ day: day() } as never);
    const moved = day();
    moved.tasks = moved.tasks.filter((t) => t.task?.id !== "FT-3");
    const move = vi.spyOn(api.day, "moveTask").mockResolvedValue({ day: moved, to: "2026-12-30" } as never);
    const read = example();
    vi.spyOn(api.projects, "getDashboardFile").mockImplementation((async (req: { name: string }) => {
      const f = await read(req.name);
      return { name: req.name, contentType: f.type, content: f.bytes };
    }) as never);

    const frame = fakeLink();
    const root = mount(<DayView project={P} date="" link={frame.link} />);
    await settle();
    expect(root.querySelector("iframe.f-template")).not.toBeNull();
    expect(root.querySelector(".f-line")).toBeNull();
    expect(root.querySelector(".f-viewkey")).toBeNull();
    expect(keysNow().some((k) => k.key === "V")).toBe(false);
    const links = [...root.querySelectorAll(".f-day-head nav a")].map((a) => [a.textContent, a.getAttribute("href")]);
    expect(links).toContainEqual(["Built-in page", `/day?p=${encodeURIComponent(P)}&builtin=1`]);

    frame.say({ kind: "ready" });
    frame.say({ kind: "act", id: 1, name: "move", args: { task: "FT-3", reason: "users are on", landBy: "07:00" } });
    await settle();
    expect(move).toHaveBeenCalledWith({
      project: P,
      date: "2026-12-29",
      task: "FT-3",
      reason: "users are on",
      startClock: "",
      endClock: "07:00",
      to: "",
    });
    expect(frame.of("result")).toEqual([{ kind: "result", id: 1, ok: true, error: undefined }]);
    // the Day the call returned is the Day the template now has
    const tasks = (frame.of("data").at(-1)!.data as { tasks: { id: string }[] }).tasks.map((t) => t.id);
    expect(tasks).toEqual(["FT-1", "FT-2"]);
  });

  it("stands in for a template of another version with the field that adds a task", async () => {
    signIn([procs.day, procs.editDay, procs.dashboard, procs.dashboardFile]);
    dashboard.value = { project: P, value: dash({ template: "day.html" }) };
    vi.spyOn(api.day, "getDay").mockResolvedValue({ day: day() } as never);
    const read = example({ "day.html": `<meta name="f10-data" content="2"><p>x</p>` });
    vi.spyOn(api.projects, "getDashboardFile").mockImplementation((async (req: { name: string }) => {
      const f = await read(req.name);
      return { name: req.name, contentType: f.type, content: f.bytes };
    }) as never);
    const root = mount(<DayView project={P} date="" />);
    await settle();
    expect(root.textContent).toContain("reads version 2 of the data");
    expect(root.querySelectorAll(".f-day-add").length).toBe(1);
    expect(root.querySelectorAll(".f-viewkey").length).toBe(1);
    expect(root.querySelector('[data-block="cards"]')).not.toBeNull();
  });

  it("draws the built-in page when the address asks for it", async () => {
    signIn([procs.day, procs.dashboard, procs.dashboardFile]);
    dashboard.value = { project: P, value: dash({ template: "day.html" }) };
    vi.spyOn(api.day, "getDay").mockResolvedValue({ day: day() } as never);
    const file = vi.spyOn(api.projects, "getDashboardFile");
    const root = mount(<DayView project={P} date="" builtin />);
    await settle();
    expect(root.querySelector("iframe")).toBeNull();
    expect(root.querySelector(".f-line")).not.toBeNull();
    expect(file).not.toHaveBeenCalled();
    expect([...root.querySelectorAll(".f-day-head nav a")].map((a) => a.textContent)).toContain("Project's page");
  });
});

describe("a project's layout", () => {
  it("draws the Day's blocks in the declared order and leaves out the rest", () => {
    const d = day({ candidates: [create(DayCandidateSchema, { task: ref("FT-8", "Rename the flag") })] });
    const all = mount(<DayBody day={d} project={P} now={seven.getTime()} />);
    expect(all.querySelector(".f-line")).not.toBeNull();
    expect([...all.querySelectorAll("[data-block]")].map((b) => b.getAttribute("data-block"))).toEqual(["cards", "moved", "candidates"]);

    // left_out is the candidates' old name: a layout that still uses it draws them, once
    const some = mount(<DayBody day={d} project={P} now={seven.getTime()} blocks={["left_out", "cards", "candidates"]} />);
    expect(some.querySelector(".f-line")).toBeNull();
    expect([...some.querySelectorAll("[data-block]")].map((b) => b.getAttribute("data-block"))).toEqual(["candidates", "cards"]);
    expect(some.textContent).not.toContain("Split the store");
  });

  it("draws nothing for the runs block, which is gone", () => {
    const root = mount(<DayBody day={day()} project={P} now={seven.getTime()} blocks={["runs", "cards"]} />);
    expect(root.querySelector('[data-block="runs"]')).toBeNull();
    expect([...root.querySelectorAll("[data-block]")].map((b) => b.getAttribute("data-block"))).toEqual(["cards"]);
  });

  it("draws the home's blocks in the declared order", () => {
    const row = (id: string, title: string, mine: boolean) =>
      create(RowSchema, { key: id, task: create(BoardTaskSchema, { ref: ref(id, title) }), stage: "building", mine });
    const board = create(BoardSchema, { rows: [row("FT-1", "Mine", true), row("FT-2", "Theirs", false)] });
    const built = mount(<HomeList board={board} project={P} query="" found={[]} />);
    expect([...built.querySelectorAll("[data-block]")].map((b) => b.getAttribute("data-block"))).toEqual(["mine", "others"]);
    const declared = mount(<HomeList board={board} project={P} query="" found={[]} blocks={["runs", "others"]} />);
    expect([...declared.querySelectorAll("[data-block]")].map((b) => b.getAttribute("data-block"))).toEqual(["others"]);
    expect(declared.textContent).not.toContain("Mine");
  });

  it("takes the project's list, skips a block this client does not draw, and falls back to the built-in one", () => {
    const builtin = ["timeline", "cards"];
    const known = ["timeline", "cards", "runs"];
    expect(blocksOf(P, "day", builtin, known)).toEqual(builtin);
    dashboard.value = { project: P, value: dash({ day: ["runs", "kanban", "cards"] }) };
    expect(blocksOf(P, "day", builtin, known)).toEqual(["runs", "cards"]);
    // a worktree's path names the same project
    expect(blocksOf("/code/widgets", "day", builtin, known)).toEqual(["runs", "cards"]);
    expect(blocksOf("github.com/acme/gadgets", "day", builtin, known)).toEqual(builtin);
  });

  it("lists the dashboard's problems on the Candidates page for a local caller only", async () => {
    dashboard.value = { project: P, value: dash({ problems: ["dashboard.theme.logo: gone.svg: file does not exist"] }) };
    vi.spyOn(api.day, "getCandidates").mockRejectedValue(new Error("offline"));
    caller.value = create(CallerSchema, { local: true });
    const local = mount(<CandidatesView project={P} />);
    expect(local.querySelector("[data-problem]")?.textContent).toBe("Dashboard: dashboard.theme.logo: gone.svg: file does not exist");
    caller.value = create(CallerSchema, { token: "phone", procedures: [procs.candidates] });
    const remote = mount(<CandidatesView project={P} />);
    expect(remote.querySelector("[data-problem]")).toBeNull();
    await settle();
  });
});

describe("a project's theme", () => {
  const theme = create(DashboardThemeSchema, { colors: { accent: "#0b5cad", bg: "#ffffff" }, dark: { accent: "#7ab8ff" } });

  describe("fills in what an older theme could not name", () => {
    const TOKENS_CSS = readFileSync(resolve(__dirname, "../../../../docs/design-system/tokens.css"), "utf8");
    const builtin = (set: "light" | "dark") => {
      const block = TOKENS_CSS.split(`[data-theme="${set}"] {`)[1].split("\n}")[0];
      return (t: string) => new RegExp(`--${t}: (#[0-9a-f]{6});`).exec(block)?.[1] ?? "";
    };
    const light = builtin("light");

    it("gives an accent the text that reads better on it", () => {
      expect(fillIn({ accent: "#0b5cad" }, light, false)).toEqual({ "accent-text": "#ffffff" });
      expect(fillIn({ accent: "#ffe08a" }, light, false)).toEqual({});
      expect(fillIn({ accent: "#0b5cad" }, builtin("dark"), true)).toEqual({ "accent-text": "#ffffff" });
      expect(fillIn({ accent: "hsl(210 80% 30%)" }, light, false)).toEqual({ "accent-text": "#ffffff" });
      expect(fillIn({ accent: "hsl(210 80% 70%)" }, builtin("dark"), true)).toEqual({});
      expect(fillIn({ accent: "#0b5cad", "accent-text": "#000000" }, light, false)).toEqual({});
    });

    it("keeps the built-in hues on a ground they read on", () => {
      const cream = fillIn({ bg: "#fbf3e4", surface: "#fffaf0", text: "#3a2a1a" }, light, false);
      expect(Object.keys(cream).sort()).toEqual(["line", "line-strong", "raised", "stripe"]);
    });

    it("lifts every colour of words on a ground they do not", () => {
      for (const [bg, surface, text] of [
        ["#101418", "#1e1e2e", "#cdd6f4"],
        ["#002b36", "#073642", "#93a1a1"],
      ]) {
        const night = fillIn({ bg, surface, text }, light, false);
        for (const t of ["muted", "agent", "ok", "warn", "bad", "merged", "focus"]) {
          expect(contrast(night[t], surface), `${t} on ${surface}`).toBeGreaterThanOrEqual(4.5);
          expect(contrast(night[t], bg), `${t} on ${bg}`).toBeGreaterThanOrEqual(4.5);
        }
      }
    });

    it("ends at the text where the theme's own text is all that is left", () => {
      const faint = fillIn({ bg: "#777777", surface: "#777777", text: "#999999" }, light, false);
      expect(faint.ok).toBe("#999999");
    });

    it("changes only the new names on a ground it cannot measure", () => {
      const some = fillIn({ surface: "rgb(20 20 30)", text: "#ffffff" }, light, false);
      expect(some.agent).toContain("color-mix");
      expect(some.ok).toBeUndefined();
    });

    it("gives way to a declared colour, and goes when the project does", () => {
      const el = document.documentElement;
      applyColors(el, create(DashboardThemeSchema, { colors: { bg: "#101418", text: "#ffffff", stripe: "#222222" } }), false);
      expect(el.style.getPropertyValue("--stripe")).toBe("#222222");
      expect(el.style.getPropertyValue("--raised")).toContain("color-mix");
      applyColors(el, undefined, false);
      expect(el.style.getPropertyValue("--stripe") + el.style.getPropertyValue("--raised")).toBe("");
    });
  });

  it("sets the scheme's colours and clears the ones it does not set", () => {
    const el = document.documentElement;
    applyColors(el, theme, false);
    expect(el.style.getPropertyValue("--accent")).toBe("#0b5cad");
    expect(el.style.getPropertyValue("--bg")).toBe("#ffffff");
    applyColors(el, theme, true);
    expect(el.style.getPropertyValue("--accent")).toBe("#7ab8ff");
    expect(el.style.getPropertyValue("--bg")).toBe("");
    applyColors(el, undefined, false);
    expect(el.style.getPropertyValue("--accent")).toBe("");
  });

  it("fills in text that reads on a band the theme colours alone", () => {
    const builtin = (t: string) => ({ "frame-text": "#ffffff", "accent-text": "#182424" })[t] ?? "";
    expect(fillIn({ frame: "#f4e9c1" }, builtin, false)["frame-text"]).toBe("#182424");
    expect(fillIn({ frame: "#203040" }, builtin, false)["frame-text"]).toBeUndefined();
    expect(fillIn({ frame: "#f4e9c1", "frame-text": "#333333" }, builtin, false)["frame-text"]).toBeUndefined();
    expect(fillIn({ frame: "hsl(40 50% 80%)" }, builtin, false)["frame-text"]).toBeUndefined();
  });

  it("is applied on every page, with its logo, and goes with the project", async () => {
    caller.value = create(CallerSchema, { token: "phone", procedures: [procs.dashboard, procs.dashboardFile] });
    const get = vi
      .spyOn(api.projects, "getDashboard")
      .mockResolvedValue({ dashboard: dash({ theme: { colors: { accent: "#0b5cad" }, logo: "logo.svg" } }) } as never);
    const read = example();
    vi.spyOn(api.projects, "getDashboardFile").mockImplementation((async (req: { name: string }) => {
      const f = await read(req.name);
      return { name: req.name, contentType: f.type, content: f.bytes };
    }) as never);

    navigate(`/day?p=${encodeURIComponent(P)}`);
    mount(<Theme />);
    await settle();
    expect(get).toHaveBeenCalledWith({ project: P });
    expect(document.documentElement.style.getPropertyValue("--accent")).toBe("#0b5cad");
    expect(logo.value).toMatch(/^blob:/);
    expect(read.asked).toEqual(["logo.svg"]);

    navigate(`/inbox?p=${encodeURIComponent(P)}`);
    await settle();
    expect(document.documentElement.style.getPropertyValue("--accent")).toBe("#0b5cad");

    get.mockResolvedValue({ dashboard: dash() } as never);
    navigate("/inbox?p=github.com/acme/gadgets");
    await settle();
    expect(document.documentElement.style.getPropertyValue("--accent")).toBe("");
    expect(logo.value).toBe("");
  });

  it("follows the tab's project when the address names none", async () => {
    caller.value = create(CallerSchema, { token: "phone", procedures: [procs.day, procs.dashboard] });
    projects.value = [create(KnownProjectSchema, { id: P, name: "widgets" })];
    setProject(P);
    const get = vi
      .spyOn(api.projects, "getDashboard")
      .mockResolvedValue({ dashboard: dash({ theme: { colors: { accent: "#0b5cad" } }, day: ["cards"] }) } as never);
    vi.spyOn(api.day, "getDay").mockResolvedValue({ day: day() } as never);
    navigate("/day");
    const root = mount(
      <>
        <Theme />
        <DayView project={P} date="" />
      </>,
    );
    await settle();
    expect(get).toHaveBeenCalledWith({ project: P });
    expect(document.documentElement.style.getPropertyValue("--accent")).toBe("#0b5cad");
    // the project's layout is used too
    expect(root.querySelector(".f-line")).toBeNull();
    expect(root.querySelector('[data-block="cards"]')).not.toBeNull();
  });

  it("keeps the built-in look for a caller who may not read it, and when the read fails", async () => {
    caller.value = create(CallerSchema, { token: "phone", procedures: [] });
    const get = vi.spyOn(api.projects, "getDashboard").mockRejectedValue(new Error("offline"));
    navigate(`/day?p=${encodeURIComponent(P)}`);
    mount(<Theme />);
    await settle();
    expect(get).not.toHaveBeenCalled();
    caller.value = create(CallerSchema, { token: "phone", procedures: [procs.dashboard] });
    navigate(`/project?p=${encodeURIComponent(P)}`);
    await settle();
    expect(get).toHaveBeenCalled();
    expect(dashboard.value).toBeNull();
    expect(document.documentElement.getAttribute("style") ?? "").not.toContain("--accent");
  });
});
