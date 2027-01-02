import { readFileSync } from "node:fs";
import { resolve } from "node:path";

import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { render } from "preact";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { BoardSchema, BoardTaskSchema, BundleMemberSchema, PrRefSchema, ProgressSchema, RowSchema, SignOffSchema } from "../../../gen/f10/v1/board_pb";
import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import { DayCandidateSchema, DayMovedSchema, DayOutSchema, DaySchema, DayTaskSchema, DayTaskState, type Day } from "../../../gen/f10/v1/day_pb";
import { DayGroupSchema, DayWindowSchema, FollowedSourceSchema } from "../../../gen/f10/v1/events_pb";
import {
  DashboardPageSchema,
  DashboardSchema,
  DashboardThemeSchema,
  KnownProjectSchema,
  type Dashboard,
} from "../../../gen/f10/v1/projects_pb";
import { NowCalendarSchema, NowHeldSchema } from "../../../gen/f10/v1/now_pb";
import { TaskRefSchema } from "../../../gen/f10/v1/tasks_pb";
import { P as procs } from "../api";
import { closeFinder, finderOpen } from "../shell/finder";
import { build, contentHeight, Refused, start, type Runner } from "../frame/page";
import { dateIn } from "../day";
import { navigate, route } from "../router";
import { scheme } from "../scheme";
import { caller } from "../session";
import { nowOf } from "../nowOf";
import { keysNow } from "../shell/keys";
import { api, projects, runs, setProject, sources } from "../store";
import { ListingBody, NowView } from "../views/Now";
import { CandidatesView } from "../views/Candidates";
import { HomeList } from "../views/Home";
import { contrast } from "./contrast";
import { blocksOf, dashboard, type ReadFile } from "./look";
import { actionsOf, templateCall, type TemplateCall } from "./actions";
import { listingOf, listingOfDay } from "../now/read";
import { known, knowing } from "../testing";
import { dayData, dayOf } from "./dayData";
import { nowData } from "./nowData";
import { NowTemplate, loadTemplate, Mismatch, READY_MS, type Link } from "./host";
import { cssRefs, cssWith, FRAME_PATH, normalize, type FromFrame, type ToFrame } from "./protocol";
import { applyColors, drawn, fillIn, logo, Theme } from "./theme";

const P = "/code/widgets";

beforeEach(() => knowing(known("widgets"), known("gadgets")));

// the example in the docs is the template these tests run
const EXAMPLE = resolve(__dirname, "../../../../docs/examples/web") + "/";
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
    if (over[name] === null) throw new Error(`the project's web directory has no file named "${name}"`);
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

/** L is a day as the page holds it: Now, or a saved Day where it takes no change. */
const L = (d: Day) => (d.editable ? listingOf(nowOf(d)) : listingOfDay(d));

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
      create(DashboardPageSchema, { name: "now", declared: !!o.day, blocks: o.day ?? ["timeline", "cards", "moved", "candidates", "apps", "finished"], template: o.template ?? "" }),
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
  it("stay inside the web directory", () => {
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
    const data = dayData(P, day(), actionsOf(1));
    expect(structuredClone(data)).toEqual(data);
    expect(JSON.parse(JSON.stringify(data))).toEqual(data);
  });
});

describe("Now's data for a template", () => {
  it("is version 2, field by field, with no date in a project that has no working days", () => {
    const now = nowOf(day({ leftOut: [], candidates: [create(DayCandidateSchema, { task: ref("FT-8", "Rename the flag"), putOff: true, putOffAt: timestampFromDate(seven), reason: "users are on" })] }), {
      finishedSince: timestampFromDate(seven),
      many: true,
      held: [create(NowHeldSchema, { task: ref("FT-8", "Rename the flag"), putOff: true, at: timestampFromDate(seven), reason: "users are on" })],
    });
    Object.assign(now.tasks[0], { label: "repairs", joinedAt: timestampFromDate(seven), movedAt: timestampFromDate(seven), untouched: true, window: undefined, carried: undefined });
    // this object is the published shape: a field that goes is a new version
    const { tasks, ...rest } = nowData(P, listingOf(now), ["reorder"]);
    expect(rest).toEqual({
      version: 2,
      project: P,
      calendar: null,
      groups: [
        { name: "merge now", reason: "green" },
        { name: "waiting", reason: "" },
      ],
      next: "FT-2",
      handOrder: false,
      finishedCount: 1,
      finishedSince: "2026-12-29T05:00:00.000Z",
      many: true,
      held: [{ id: "FT-8", title: "Rename the flag", reason: "users are on", putOff: true, at: "2026-12-29T05:00:00.000Z", backOn: null, dayNamed: false, window: null }],
      candidates: [
        { id: "FT-8", title: "Rename the flag", putOff: true, putOffAt: "2026-12-29T05:00:00.000Z", backOn: null, dayNamed: false, removed: false, reason: "users are on", progress: null, why: "", priority: "", status: "" },
      ],
      candidatesMore: 0,
      checkedAt: null,
      checkError: "",
      actions: ["reorder"],
    });
    expect(tasks.map((t) => t.id)).toEqual(["FT-1", "FT-2", "FT-3"]);
    expect(tasks[1]).toEqual({
      id: "FT-2",
      title: "Three quick repairs",
      url: "",
      pr: { number: 32, title: "Repair three things", url: "https://example.com/pull/32", state: "open", checks: "green" },
      group: "merge now",
      note: "touches billing",
      label: "repairs",
      after: [{ id: "FT-1", title: "Load the board at once" }],
      additions: 0,
      deletions: 0,
      state: "planned",
      landedAt: null,
      joinedAt: "2026-12-29T05:00:00.000Z",
      movedAt: "2026-12-29T05:00:00.000Z",
      untouched: true,
      window: null,
      must: false,
      leftOverSince: null,
      mustSince: null,
      windowMissed: false,
      back: null,
      yours: ["note"],
      stage: "in review",
      next: "",
      alone: false,
      noteOutdated: false,
      takenOver: false,
      progress: null,
      members: [],
    });
    expect(structuredClone(tasks)).toEqual(tasks);
  });

  it("has the working day of a project that has them, in both versions", () => {
    const now = nowOf(day(), {
      calendar: create(NowCalendarSchema, { date: "2026-12-28", zone: "Europe/Berlin", working: true, startsAt: timestampFromDate(new Date(seven.getTime() - 3600_000)) }),
      held: [create(NowHeldSchema, { task: ref("FT-8", "Rename the flag"), putOff: true, at: timestampFromDate(seven), reason: "users are on", backOn: "2026-12-29", stage: "ready" })],
    });
    Object.assign(now.tasks[0], { must: true, mustSince: "2026-12-27", leftOverSince: "2026-12-24", windowMissed: true, carried: { from: "2026-12-24", reason: "late", stage: "ready", next: "" } });
    const l = listingOf(now);
    const two = nowData(P, l, []);
    expect(two.calendar).toEqual({ date: "2026-12-28", zone: "Europe/Berlin", working: true });
    expect(two.tasks[1]).toMatchObject({ must: true, mustSince: "2026-12-27", leftOverSince: "2026-12-24", windowMissed: true, back: { putOffOn: "2026-12-24", reason: "late", stage: "ready", next: "" } });
    expect(two.held[0]).toMatchObject({ backOn: "2026-12-29", dayNamed: false });
    // the clock is on the next date, and the work still on this one
    const one = dayData(P, dayOf(l, Date.UTC(2026, 11, 29, 1)), []);
    expect(one).toMatchObject({ date: "2026-12-28", zone: "Europe/Berlin", moved: [{ id: "FT-8", to: "2026-12-29", reason: "users are on", stage: "ready" }] });
    expect(one.tasks[1]).toMatchObject({ must: true, carried: { from: "2026-12-24" } });
  });

  it("is, for version 1, a Day of the date the clock is at", () => {
    const l = listingOf(nowOf(day({ earlier: "2026-12-28" })));
    for (const at of [seven.getTime(), seven.getTime() + 8 * 24 * 3600_000]) {
      const d = dayOf(l, at);
      expect(d.date).toBe(dateIn(d.zone, at));
      expect([d.editable, d.saved, d.earlier]).toEqual([true, true, "2026-12-28"]);
    }
    expect(dayOf(listingOf(nowOf({})), 0).saved).toBe(false);
    const saved = day({ editable: false });
    expect(dayOf(listingOfDay(saved), 0)).toBe(saved);
  });
});

describe("a template's actions", () => {
  it("are the page's own changes, each read into one call", () => {
    expect(templateCall(1, "reorder", { tasks: ["FT-2", "FT-1"] })).toEqual({
      kind: "edit",
      task: "",
      change: { case: "order", value: { tasks: ["FT-2", "FT-1"] } },
    });
    expect(templateCall(1, "group", { task: "FT-2", group: " waiting " })).toEqual({
      kind: "edit",
      task: "FT-2",
      change: { case: "group", value: "waiting" },
    });
    expect(templateCall(1, "note", { task: "FT-2", note: "" })).toEqual({ kind: "edit", task: "FT-2", change: { case: "note", value: "" } });
    expect(templateCall(1, "after", { task: "FT-2", after: ["FT-1"] })).toEqual({
      kind: "edit",
      task: "FT-2",
      change: { case: "after", value: { tasks: ["FT-1"] } },
    });
    expect(templateCall(1, "add", { task: "FT-9" })).toEqual({ kind: "edit", task: "FT-9", change: { case: "added", value: { task: "FT-9" } } });
    expect(templateCall(1, "remove", { task: "FT-2" })).toEqual({ kind: "edit", task: "FT-2", change: { case: "removed", value: "" } });
    expect(templateCall(1, "move", { task: "FT-2", reason: "users are on" })).toEqual({ kind: "putOff", task: "FT-2", reason: "users are on" });
    // a time needs a date, and the template is told so
    expect(templateCall(1, "move", { task: "FT-2", landBy: "07:00" })).toContain("takes no time");
  });

  it("refuse a name outside the table, and nothing beyond the list is in it", () => {
    for (const name of ["finish", "start", "steer", "answer", "propose", "sendText", "constructor", "__proto__", ""]) {
      expect(templateCall(1, name, { task: "FT-2" })).toBeTypeOf("string");
    }
    expect(actionsOf(1).sort()).toEqual(["add", "after", "group", "move", "note", "remove", "reorder"]);
    expect(actionsOf(2).sort()).toEqual(["add", "after", "group", "note", "putOff", "remove", "reorder"]);
    expect(templateCall(2, "putOff", { task: "FT-2" })).toEqual({ kind: "putOff", task: "FT-2", reason: "" });
    expect(templateCall(2, "move", { task: "FT-2" })).toBeTypeOf("string");
    // what needs a date is there in a project with working days alone
    expect(actionsOf(1, true)).toContain("window");
    expect(actionsOf(1, true)).not.toContain("must");
    expect(actionsOf(2, true)).toEqual(expect.arrayContaining(["window", "must"]));
    expect(templateCall(2, "must", { task: "FT-2", must: true })).toBeTypeOf("string");
    expect(templateCall(2, "must", { task: "FT-2", must: true }, true)).toEqual({ kind: "edit", task: "FT-2", change: { case: "must", value: true } });
    expect(templateCall(2, "must", { task: "FT-2" }, true)).toBeTypeOf("string");
    expect(templateCall(2, "window", { task: "FT-2", end: seven.toISOString() }, true)).toMatchObject({ kind: "edit", change: { case: "window", value: { end: timestampFromDate(seven) } } });
    expect(templateCall(2, "window", { task: "FT-2", end: "late" }, true)).toBeTypeOf("string");
    expect(templateCall(2, "putOff", { task: "FT-2", to: "2027-01-04" })).toContain("no working days");
    expect(templateCall(2, "putOff", { task: "FT-2", to: "2027-01-04", landBy: "07:00" }, true)).toEqual({ kind: "putOff", task: "FT-2", reason: "", to: "2027-01-04", from: "", before: "07:00" });
    expect(templateCall(1, "move", { task: "FT-2", landBy: "7" }, true)).toBeTypeOf("string");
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
      ["window", { task: "FT-2", end: "2026-12-29T05:00:00Z" }],
      ["add", {}],
      ["add", null],
      ["remove", { reason: "x" }],
      ["remove", { task: "FT-2", reason: {} }],
      ["move", { task: "FT-2", landBy: "07:00" }],
      ["move", { task: "FT-2", notBefore: "06:00" }],
      ["move", { task: { id: "FT-2" } }],
    ];
    for (const [name, args] of bad) expect(templateCall(1, name, args), `${name} ${JSON.stringify(args)}`).toBeTypeOf("string");
  });
});

describe("loading a template", () => {
  it("reads the page and every file it names", async () => {
    const read = example();
    const b = await loadTemplate("now.html", read);
    expect(b.version).toBe(2);
    expect(b.base).toBe("");
    expect(Object.keys(b.files).sort()).toEqual(["lib/el.js", "now.css", "now.js"]);
    expect(read.asked[0]).toBe("now.html");
  });

  it("reads what a stylesheet names, from the stylesheet's own directory", async () => {
    const read = example({
      "pages/now.html": `<meta name="f10-data" content="1"><link rel="stylesheet" href="../css/now.css"><img src="shot.png">`,
      "css/now.css": `body{background:url(img/bg.svg)} @font-face{src:url("../fonts/a.svg")}`,
      "css/img/bg.svg": "<svg/>",
      "fonts/a.svg": "<svg/>",
      "pages/shot.png": "png",
    });
    const b = await loadTemplate("pages/now.html", read);
    expect(b.base).toBe("pages");
    expect(Object.keys(b.files).sort()).toEqual(["css/img/bg.svg", "css/now.css", "fonts/a.svg", "pages/shot.png"]);
  });

  it("says which version the template reads when this client cannot give it", async () => {
    const none = loadTemplate("now.html", example({ "now.html": "<p>no version</p>" }));
    await expect(none).rejects.toBeInstanceOf(Mismatch);
    await expect(none).rejects.toThrow("does not say which version");
    const newer = loadTemplate("now.html", example({ "now.html": `<meta name="f10-data" content="7"><p>x</p>` }));
    await expect(newer).rejects.toBeInstanceOf(Mismatch);
    await expect(newer).rejects.toThrow("reads version 7 of the data, and this f10 web gives version 1 or 2");
  });

  it("fails with the name of a file that is missing or outside the directory", async () => {
    await expect(loadTemplate("now.html", example({ "lib/el.js": null }))).rejects.toThrow('no file named "lib/el.js"');
    const out = example({ "now.html": `<meta name="f10-data" content="1"><script src="../../secret.js"></script>` });
    await expect(loadTemplate("now.html", out)).rejects.toThrow("../../secret.js leads outside the web directory");
    expect(out.asked).toEqual(["now.html"]);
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
    const b = await loadTemplate("now.html", read);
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
    const { out, f10 } = await boot(example(), nowData(P, L(day()), actionsOf(2)));
    expect(out.filter((m) => m.kind === "error")).toEqual([]);
    expect(out.at(-1)).toEqual({ kind: "ready" });
    expect(order).toEqual(["lib/el.js", "now.js"]);
    expect(f10.version).toBe(2);
    expect(document.documentElement.style.getPropertyValue("--accent")).toBe("#0b5cad");
    expect(document.head.querySelector("style")?.textContent).toContain(".lanes");
    expect(document.querySelector(".sum")?.textContent).toBe("1 finished, 0 put off");
    expect([...document.querySelectorAll(".lane")].map((l) => l.getAttribute("data-group"))).toEqual(["merge now", "waiting"]);
    expect([...document.querySelectorAll(".task")].map((t) => t.getAttribute("data-task"))).toEqual(["FT-1", "FT-2", "FT-3"]);
    expect(document.querySelector("script")).toBeNull();
  });

  it("asks for a change and for a task's card, and draws each new copy of the data", async () => {
    const { out, receive } = await boot(example(), nowData(P, L(day()), actionsOf(2)));
    (document.querySelector('[data-task="FT-2"] [data-act="later"]') as HTMLElement).click();
    expect(out.at(-1)).toEqual({ kind: "act", id: 1, name: "reorder", args: { tasks: ["FT-1", "FT-3", "FT-2"] } });
    (document.querySelector('[data-task="FT-3"] [data-act="put-off"]') as HTMLElement).click();
    expect(out.at(-1)).toMatchObject({ kind: "act", id: 2, name: "putOff", args: { task: "FT-3" } });
    (document.querySelector('[data-task="FT-2"] .name') as HTMLElement).click();
    expect(out.at(-1)).toEqual({ kind: "open", task: "FT-2" });

    await receive({ kind: "result", id: 2, ok: false, error: "the Day of a past date takes no change" });
    await tick();
    expect(document.getElementById("status")?.textContent).toBe("the Day of a past date takes no change");

    const next = day();
    next.tasks[2].group = "merge now";
    next.tasks = [next.tasks[0], next.tasks[2], next.tasks[1]];
    await receive({ kind: "data", data: nowData(P, L(next), actionsOf(2)) });
    expect([...document.querySelectorAll(".task")].map((t) => t.getAttribute("data-task"))).toEqual(["FT-1", "FT-3", "FT-2"]);
  });

  it("offers no change to a reader", async () => {
    await boot(example(), nowData(P, L(day()), []));
    expect(document.querySelectorAll("[data-act]").length).toBe(0);
  });

  it("resolves a change that was made and rejects one that was refused", async () => {
    const { receive, f10 } = await boot(example(), nowData(P, L(day()), actionsOf(2)));
    const made = f10.act("note", { task: "FT-2", note: "x" });
    const refused = f10.act("finish", { task: "FT-2" });
    await receive({ kind: "result", id: 1, ok: true });
    await receive({ kind: "result", id: 2, ok: false, error: '"finish" is not an action a template can take' });
    await expect(made).resolves.toBeUndefined();
    await expect(refused).rejects.toBeInstanceOf(Refused);
    await expect(refused).rejects.toThrow("not an action a template can take");
  });

  it("names an inline script and a module script instead of drawing a dead page", async () => {
    const inline = await boot(example({ "now.html": `<meta name="f10-data" content="1"><p id="x">hi</p><script>alert(1)</script>` }), {});
    expect(inline.out).toEqual([{ kind: "error", message: expect.stringContaining("inline script") }]);
    expect(order).toEqual([]);
    expect(document.getElementById("x")).toBeNull();

    const mod = await boot(example({ "now.html": `<meta name="f10-data" content="1"><script type="module" src="now.js"></script>` }), {});
    expect(mod.out).toEqual([{ kind: "error", message: expect.stringContaining("now.js is a module script") }]);
    expect(order).toEqual([]);
  });

  it("reports a script that throws", async () => {
    const { out } = await boot(example({ "now.js": "undefinedFunction()" }), {});
    expect(out.some((m) => m.kind === "ready")).toBe(false);
    expect(out.at(-1)).toMatchObject({ kind: "error", message: expect.stringContaining("undefinedFunction") });
  });

  it("reports the height of its content, not of its own window", () => {
    const body = { getBoundingClientRect: () => ({ bottom: 99.2 }) };
    const win = { document: { body }, scrollY: 0, getComputedStyle: () => ({ marginBottom: "8px" }) } as unknown as Window;
    // a document is never shorter than its window, so a height read off it could only grow
    expect(contentHeight(win)).toBe(108);
  });

  it("passes Cmd+K on, unless the template took it", () => {
    // a window of its own, because every frame started on this one listens too
    const win = Object.assign(new EventTarget(), { document }) as unknown as Window;
    let take = false;
    win.addEventListener("keydown", (e) => take && e.preventDefault());
    const out: FromFrame[] = [];
    start(win, (m) => out.push(m), runHere);
    const press = () => win.dispatchEvent(new KeyboardEvent("keydown", { key: "k", metaKey: true, cancelable: true }));
    press();
    take = true;
    press();
    expect(out).toEqual([{ kind: "find" }]);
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
  function host(o: { day?: Day; perform?: ((c: TemplateCall) => Promise<void>) | null; read?: ReadFile; now?: number } = {}) {
    const frame = fakeLink();
    const perform = o.perform === null ? undefined : (o.perform ?? vi.fn(async () => {}));
    const view = (d: Day) => (
      <NowTemplate
        project={P}
        template="now.html"
        listing={L(d)}
        now={o.now ?? 0}
        theme={create(DashboardThemeSchema, { colors: { accent: "#0b5cad" } })}
        read={o.read ?? example()}
        perform={perform}
        builtin={<p id="builtin">the built-in Day</p>}
        builtinHref="/home?builtin=1"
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
    expect(init.version).toBe(2);
    expect(Object.keys(init.files).sort()).toEqual(["lib/el.js", "now.css", "now.js"]);
    expect(init.theme.colors.accent).toBe("#0b5cad");
    expect(init.data).toEqual(nowData("github.com/acme/widgets", L(day()), actionsOf(2)));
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

  it("opens the finder when the template's frame asks for it", async () => {
    caller.value = create(CallerSchema, { local: true });
    setProject("/code/widgets");
    const { frame } = host();
    await settle();
    frame.say({ kind: "ready" });
    frame.say({ kind: "find" });
    expect(finderOpen.value).toBe(true);
    closeFinder();
    caller.value = null;
  });

  it("makes a change the template asks for, with nothing of the template's but the change", async () => {
    const { frame, perform } = host();
    await settle();
    frame.say({ kind: "ready" });
    // a project and a date the frame names are not read at all
    frame.say({
      kind: "act",
      id: 4,
      name: "putOff",
      args: { task: "FT-2", reason: "late", project: "/other", date: "2020-01-01", day: "2020-01-01" },
    });
    await settle();
    expect(perform).toHaveBeenCalledTimes(1);
    expect(perform).toHaveBeenCalledWith({ kind: "putOff", task: "FT-2", reason: "late" });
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
    expect(frame.of("result")).toEqual([{ kind: "result", id: 1, ok: false, error: "Nothing can be changed from here." }]);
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
    expect(route.value.path).toBe("/widgets/tasks/FT-2");
  });

  it("shows a template's error and a way to the built-in page", async () => {
    const { root, frame } = host();
    await settle();
    frame.say({ kind: "error", message: "el is not defined" });
    await settle();
    expect(root.querySelector('[role="alert"]')?.textContent).toContain("el is not defined");
    expect(root.querySelector("a")?.getAttribute("href")).toBe("/home?builtin=1");
    expect(root.querySelector("iframe")).toBeNull();
    expect(frame.closed).toBe(true);
  });

  it("shows the same for a missing file, a frame that left and one that never answers", async () => {
    const missing = host({ read: example({ "now.js": null }) });
    await settle();
    expect(missing.root.querySelector('[role="alert"]')?.textContent).toContain('no file named "now.js"');
    expect(missing.root.querySelector("a")?.getAttribute("href")).toBe("/home?builtin=1");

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
    const { root, frame } = host({ read: example({ "now.html": `<meta name="f10-data" content="3"><p>x</p>` }) });
    await settle();
    expect(root.querySelector('[role="status"]')?.textContent).toContain("reads version 3 of the data");
    expect(root.querySelector("#builtin")).not.toBeNull();
    expect(root.querySelector("iframe")).toBeNull();
    expect(frame.sent).toEqual([]);
  });
});

describe("a template of version 1", () => {
  const v1 = (more: Record<string, string> = {}) => example({ "old.html": `<meta name="f10-data" content="1"><main></main>`, ...more });
  const host = (d: Day, now: number) => {
    const frame = fakeLink();
    const view = (at: number) => (
      <NowTemplate project={P} template="old.html" listing={L(d)} now={at} theme={undefined} read={v1()} perform={d.editable ? async () => {} : undefined} builtin={<p id="builtin" />} builtinHref="/home?builtin=1" link={frame.link} />
    );
    const root = mount(view(now));
    return { root, frame, at: (t: number) => render(view(t), root) };
  };

  it("still gets the Day it was written for, and puts a task off as it did", async () => {
    const { frame } = host(day(), seven.getTime());
    await settle();
    const [init] = frame.of("init");
    expect(init.version).toBe(1);
    expect(init.data).toMatchObject({ version: 1, saved: true, editable: true, actions: actionsOf(1) });
    frame.say({ kind: "ready" });
    frame.say({ kind: "act", id: 1, name: "move", args: { task: "FT-2" } });
    await settle();
    expect(frame.of("result")).toEqual([{ kind: "result", id: 1, ok: true, error: undefined }]);
  });

  it("gets the new date once midnight has passed, with nothing else changed", async () => {
    const eve = new Date(2026, 11, 29, 23, 59).getTime();
    const { frame, at } = host(day(), eve);
    await settle();
    frame.say({ kind: "ready" });
    await settle();
    const dates = () => frame.of("data").map((m) => (m.data as { date: string }).date);
    const before = dates().length;
    at(eve + 30_000);
    await settle();
    expect(dates().at(-1)).toBe("2026-12-29");
    at(eve + 120_000);
    await settle();
    expect(dates().at(-1)).toBe("2026-12-30");
    expect(dates().length).toBeGreaterThan(before);
  });

  it("draws a saved Day too, where one of version 2 leaves it to the built-in page with no word", async () => {
    const { frame } = host(day({ editable: false }), 0);
    await settle();
    expect(frame.of("init")[0].data).toMatchObject({ date: "2026-12-29", editable: false, actions: [] });
    const two = fakeLink();
    const root = mount(
      <NowTemplate project={P} template="now.html" listing={listingOfDay(day())} now={0} theme={undefined} read={example()} builtin={<p id="builtin" />} builtinHref="/finished?builtin=1" link={two.link} />,
    );
    await settle();
    expect(root.querySelector("#builtin")).not.toBeNull();
    expect(root.querySelector('iframe, [role="status"]')).toBeNull();
    expect(two.sent).toEqual([]);
  });
});

describe("the Now page with a template", () => {
  const signIn = (procedures: string[]) => {
    caller.value = create(CallerSchema, { token: "phone", procedures });
  };

  it("draws the project's page, puts a task off through the page's own call, and offers the built-in page", async () => {
    signIn([procs.now, procs.editNow, procs.putOff, procs.dashboard, procs.dashboardFile]);
    dashboard.value = { project: P, value: dash({ template: "now.html" }) };
    vi.spyOn(api.now, "getNow").mockResolvedValue({ now: nowOf(day()) } as never);
    const moved = day();
    moved.tasks = moved.tasks.filter((t) => t.task?.id !== "FT-3");
    const putOff = vi.spyOn(api.now, "putOff").mockResolvedValue({ now: nowOf(moved) } as never);
    const read = example();
    vi.spyOn(api.projects, "getDashboardFile").mockImplementation((async (req: { name: string }) => {
      const f = await read(req.name);
      return { name: req.name, contentType: f.type, content: f.bytes };
    }) as never);

    const frame = fakeLink();
    const root = mount(<NowView project={P} link={frame.link} />);
    await settle();
    expect(root.querySelector("iframe.f-template")).not.toBeNull();
    expect(root.querySelector(".f-line")).toBeNull();
    expect(root.querySelector(".f-viewkey")).toBeNull();
    expect(keysNow().some((k) => k.key === "V")).toBe(false);
    const links = [...root.querySelectorAll(".f-now-head nav a")].map((a) => [a.textContent, a.getAttribute("href")]);
    expect(links).toContainEqual(["Built-in page", `/widgets/home?builtin=1`]);

    frame.say({ kind: "ready" });
    frame.say({ kind: "act", id: 1, name: "putOff", args: { task: "FT-3", reason: "users are on" } });
    await settle();
    expect(putOff).toHaveBeenCalledWith({ project: P, task: "FT-3", reason: "users are on" });
    expect(frame.of("result")).toEqual([{ kind: "result", id: 1, ok: true, error: undefined }]);
    // what the call returned is what the template now has
    const tasks = (frame.of("data").at(-1)!.data as { tasks: { id: string }[] }).tasks.map((t) => t.id);
    expect(tasks).toEqual(["FT-1", "FT-2"]);
  });

  it("gives a template the host's state as it is now, not as the listing was read", async () => {
    signIn([procs.now, procs.dashboard, procs.dashboardFile]);
    dashboard.value = { project: P, value: dash({ template: "now.html" }) };
    vi.spyOn(api.now, "getNow").mockResolvedValue({ now: nowOf(day(), { checkError: "gh did not answer in time" }) } as never);
    const read = example();
    vi.spyOn(api.projects, "getDashboardFile").mockImplementation((async (req: { name: string }) => {
      const f = await read(req.name);
      return { name: req.name, contentType: f.type, content: f.bytes };
    }) as never);

    const frame = fakeLink();
    mount(<NowView project={P} link={frame.link} />);
    await settle();
    frame.say({ kind: "ready" });
    await settle();
    const told = () => (frame.of("data").at(-1)!.data as { checkError: string }).checkError;
    expect(told()).toBe("gh did not answer in time");

    sources.value = [create(FollowedSourceSchema, { name: "host", answeredAt: timestampFromDate(seven) })];
    await settle();
    expect(told()).toBe("");
    sources.value = [];
  });

  it("stands in for a template of another version with the field that adds a task", async () => {
    signIn([procs.now, procs.editNow, procs.dashboard, procs.dashboardFile]);
    dashboard.value = { project: P, value: dash({ template: "now.html" }) };
    vi.spyOn(api.now, "getNow").mockResolvedValue({ now: nowOf(day()) } as never);
    const read = example({ "now.html": `<meta name="f10-data" content="3"><p>x</p>` });
    vi.spyOn(api.projects, "getDashboardFile").mockImplementation((async (req: { name: string }) => {
      const f = await read(req.name);
      return { name: req.name, contentType: f.type, content: f.bytes };
    }) as never);
    const root = mount(<NowView project={P} />);
    await settle();
    expect(root.textContent).toContain("reads version 3 of the data");
    expect(root.querySelectorAll(".f-now-add").length).toBe(1);
    expect(root.querySelectorAll(".f-viewkey").length).toBe(1);
    expect(root.querySelector('[data-block="cards"]')).not.toBeNull();
  });

  it("draws the built-in page when the address asks for it", async () => {
    signIn([procs.now, procs.dashboard, procs.dashboardFile]);
    dashboard.value = { project: P, value: dash({ template: "now.html" }) };
    vi.spyOn(api.now, "getNow").mockResolvedValue({ now: nowOf(day()) } as never);
    const file = vi.spyOn(api.projects, "getDashboardFile");
    const root = mount(<NowView project={P} builtin />);
    await settle();
    expect(root.querySelector("iframe")).toBeNull();
    expect(root.querySelector('[data-block="cards"]')).not.toBeNull();
    expect(file).not.toHaveBeenCalled();
    expect([...root.querySelectorAll(".f-now-head nav a")].map((a) => a.textContent)).toContain("Project's page");
  });
});

describe("a project's layout", () => {
  it("draws the Day's blocks in the declared order and leaves out the rest", () => {
    const d = day({ candidates: [create(DayCandidateSchema, { task: ref("FT-8", "Rename the flag") })] });
    const all = mount(<ListingBody listing={listingOfDay(d)} project={P} now={seven.getTime()} />);
    expect(all.querySelector(".f-line")).toBeNull();
    const line = mount(<ListingBody listing={listingOfDay(d)} project={P} now={seven.getTime()} named />);
    expect(line.querySelector(".f-line")).not.toBeNull();
    expect([...all.querySelectorAll("[data-block]")].map((b) => b.getAttribute("data-block"))).toEqual(["cards", "moved"]);
    const l = { ...L(d), nextUp: d.candidates };
    const now = mount(<ListingBody listing={l} project={P} now={seven.getTime()} />);
    expect([...now.querySelectorAll("[data-block]")].map((b) => b.getAttribute("data-block"))).toEqual(["cards", "candidates", "finished"]);

    // left_out is the candidates' old name: a layout that still uses it draws them, once
    const some = mount(<ListingBody listing={l} project={P} now={seven.getTime()} blocks={["left_out", "cards", "candidates"]} />);
    expect(some.querySelector(".f-line")).toBeNull();
    expect([...some.querySelectorAll("[data-block]")].map((b) => b.getAttribute("data-block"))).toEqual(["candidates", "cards"]);
    expect(some.textContent).not.toContain("Split the store");
  });

  it("draws nothing for the runs block, which is gone", () => {
    const root = mount(<ListingBody listing={listingOfDay(day())} project={P} now={seven.getTime()} blocks={["runs", "cards"]} />);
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
    expect(blocksOf(P, "now", builtin, known)).toEqual(builtin);
    dashboard.value = { project: P, value: dash({ day: ["runs", "kanban", "cards"] }) };
    expect(blocksOf(P, "now", builtin, known)).toEqual(["runs", "cards"]);
    // a worktree's path names the same project
    expect(blocksOf("/code/widgets", "now", builtin, known)).toEqual(["runs", "cards"]);
    expect(blocksOf("github.com/acme/gadgets", "now", builtin, known)).toEqual(builtin);
  });

  it("lists the problems of the project's look on the Tasks page for a local caller only", async () => {
    dashboard.value = { project: P, value: dash({ problems: ["web.theme.logo: gone.svg: file does not exist"] }) };
    vi.spyOn(api.day, "getCandidates").mockRejectedValue(new Error("offline"));
    caller.value = create(CallerSchema, { local: true });
    const local = mount(<CandidatesView project={P} />);
    expect(local.querySelector("[data-problem]")?.textContent).toBe("f10 web: web.theme.logo: gone.svg: file does not exist");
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

    navigate(`/widgets/home`);
    mount(<Theme />);
    await settle();
    expect(get).toHaveBeenCalledWith({ project: P });
    expect(document.documentElement.style.getPropertyValue("--accent")).toBe("#0b5cad");
    expect(logo.value).toMatch(/^blob:/);
    expect(read.asked).toEqual(["logo.svg"]);

    navigate(`/widgets/notifications`);
    await settle();
    expect(document.documentElement.style.getPropertyValue("--accent")).toBe("#0b5cad");

    get.mockResolvedValue({ dashboard: dash() } as never);
    navigate("/notifications?p=github.com/acme/gadgets");
    await settle();
    expect(document.documentElement.style.getPropertyValue("--accent")).toBe("");
    expect(logo.value).toBe("");
  });

  it("follows the tab's project when the address names none", async () => {
    caller.value = create(CallerSchema, { token: "phone", procedures: [procs.now, procs.dashboard] });
    projects.value = [create(KnownProjectSchema, { id: P, name: "widgets" })];
    setProject(P);
    const get = vi
      .spyOn(api.projects, "getDashboard")
      .mockResolvedValue({ dashboard: dash({ theme: { colors: { accent: "#0b5cad" } }, day: ["cards"] }) } as never);
    vi.spyOn(api.now, "getNow").mockResolvedValue({ now: nowOf(day()) } as never);
    navigate("/home");
    const root = mount(
      <>
        <Theme />
        <NowView project={P} />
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
    navigate(`/widgets/home`);
    mount(<Theme />);
    await settle();
    expect(get).not.toHaveBeenCalled();
    caller.value = create(CallerSchema, { token: "phone", procedures: [procs.dashboard] });
    navigate(`/widgets/tasks`);
    await settle();
    expect(get).toHaveBeenCalled();
    expect(dashboard.value).toBeNull();
    expect(document.documentElement.getAttribute("style") ?? "").not.toContain("--accent");
  });
});
