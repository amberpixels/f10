import { clone, create } from "@bufbuild/protobuf";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import { EventSchema } from "../../../gen/f10/v1/events_pb";
import { SettingEntrySchema, SettingsPaceSchema, SettingsProblemSchema, SettingSchema } from "../../../gen/f10/v1/projects_pb";
import { P } from "../api";
import { Leaving } from "../shell/Leaving";
import { leave as leaveField, mount, press, q, settled, unmountAll } from "../kit/testing";
import { address, api, onEvent } from "../store";
import { navigate, route } from "../router";
import { caller } from "../session";
import { idOf } from "../settings/saving";
import { onDevice, SampleFiles } from "../settings/sample";
import { originWords } from "../settings/model";
import { rowOf, rows } from "../shell/pages";
import { known, knowing } from "../testing";
import { atStake, leave } from "../unsent";
import { SettingsView } from "./Settings";

const SLUGS = ["about", "tasks", "flow", "speed", "review", "agents", "away", "days", "servers", "advanced", "notifications", "defaults", "devices"];
let files: SampleFiles;

function Page() {
  const { place } = address.value;
  return <SettingsView project="/code/widgets" section={"section" in place ? place.section : ""} />;
}

beforeEach(() => {
  files = new SampleFiles();
  knowing(known("widgets"));
  caller.value = create(CallerSchema, { local: true });
  vi.spyOn(api.projects, "getSettings").mockImplementation((async () => ({ settings: await files.read() })) as never);
  vi.spyOn(api.projects, "changeSetting").mockImplementation(((c: Parameters<SampleFiles["change"]>[0]) => files.change(c)) as never);
});

afterEach(() => {
  unmountAll();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  caller.value = null;
  navigate("/");
});

async function open(section = "", query = "") {
  navigate(`/widgets/settings${section && `/${section}`}${query}`);
  const root = mount(<Page />);
  await settled();
  return root;
}

const row = (id: string) => q(`[data-setting="${id}"]`);
const inRow = <T extends HTMLElement = HTMLElement>(id: string, sel: string) => q<T>(sel, row(id));
const said = () => q("[data-said]").textContent;
const named = (id: string, text: string) => [...row(id).querySelectorAll("button")].find((b) => b.textContent!.trim() === text)!;
async function click(el: HTMLElement) {
  el.focus();
  el.click();
  await settled();
}
async function type(el: HTMLInputElement, text: string) {
  el.focus();
  el.value = text;
  el.dispatchEvent(new InputEvent("input", { bubbles: true }));
  await settled();
}

describe("every setting", () => {
  it("is on the page once, with a control, in a form or counted in Advanced", async () => {
    const drawn: string[] = [];
    const formed: string[] = [];
    let counted = 0;
    for (const slug of SLUGS) {
      const root = await open(slug);
      expect(q("[data-section]").dataset.section).toBe(slug);
      for (const li of root.querySelectorAll<HTMLElement>("[data-setting]")) {
        drawn.push(li.dataset.setting!);
        expect(li.querySelector(".ctl :is(input, textarea, button)"), li.dataset.setting).not.toBeNull();
      }
      formed.push(...[...root.querySelectorAll<HTMLElement>("[data-editor]")].map((x) => x.dataset.editor!));
      counted += Number(root.querySelector<HTMLElement>("[data-count]")?.dataset.count ?? 0);
      unmountAll();
    }
    const plain = files.settings.entries.filter((e) => !e.noControl);
    expect(drawn.sort()).toEqual(plain.map(idOf).sort());
    expect(formed.sort()).toEqual(["person agents", "project agents", "project flows", "project services"]);
    expect(counted).toBe(files.settings.entries.length - plain.length - formed.length);
    expect(q(".f-secnav")).toBeNull();
  });

  it("gets its control from its kind, a new one too", async () => {
    const add = (name: string, kind: object, more: object = {}) =>
      files.settings.entries.push(create(SettingEntrySchema, { name, label: `The ${name}`, about: "New", group: "Tasks", changeable: true, writes: files.entry("project debug").writes, kind, ...more }));
    add("new.switch", { name: "switch", choices: ["on", "off"] }, { value: "on" });
    add("new.choice", { name: "choice", choices: ["a", "b"] }, { words: [{ value: "a", label: "First" }, { value: "b", label: "Second" }] });
    add("new.many", { name: "choice", choices: ["a", "b", "c", "d", "e"] });
    add("new.lines", { name: "choice", choices: ["a", "b"] }, { words: [{ value: "a", label: "First", line: "What it does" }] });
    add("new.days", { name: "choices", choices: ["a", "b"] }, { value: "a" });
    add("new.number", { name: "number" });
    add("new.time", { name: "time" });
    add("new.text", { name: "text" });
    add("new.unheard", { name: "colour" });
    add("new.section", { name: "switch" }, { group: "Brand new" });
    await open("tasks");
    const has = (name: string, sel: string) => expect(inRow(`project new.${name}`, sel), name).not.toBeNull();
    has("switch", "input[role=switch]:checked");
    has("choice", ".f-seg button");
    has("many", ".f-select button");
    has("lines", "input[type=radio]");
    has("days", ".f-choices input:checked");
    has("number", "input[inputmode=numeric]");
    has("time", "input[type=time]");
    has("text", "input[type=text]");
    has("unheard", "input[type=text]");
    unmountAll();
    await open("brand-new");
    expect(row("project new.section")).not.toBeNull();
  });
});

describe("a section", () => {
  it("has an address, and Settings stays lit", async () => {
    await open("review");
    expect(q(".f-secnav [aria-current]").textContent).toBe("Review and merge");
    expect(q(".f-secnav [aria-current]").getAttribute("href")).toBe("/widgets/settings/review");
    expect(rowOf(address.value.place)).toBe("settings");
    expect([...document.querySelectorAll(".f-secnav h2")].map((h) => h.textContent)).toEqual(["widgets", "You, in every project"]);
    unmountAll();
    await open("no-such-section");
    expect(q("[data-section]").dataset.section).toBe("about");
  });

  it("is a page of its own on a phone, with a link back to the list", async () => {
    vi.stubGlobal("matchMedia", (m: string) => ({ matches: m.includes("600px"), addEventListener() {}, removeEventListener() {} }));
    await open();
    expect(q(".f-settings").dataset.open).toBeUndefined();
    navigate("/widgets/settings/review");
    await settled();
    expect(q(".f-settings").dataset.open).toBe("review");
    expect(q(".f-setback").getAttribute("href")).toBe("/widgets/settings");
    expect(document.activeElement).toBe(q("#settings-section"));
  });
});

describe("a control", () => {
  it("saves at once, says so and offers Undo, which then hands the focus back", async () => {
    await open("review");
    await click(named("project catchup", "Merge"));
    expect(inRow("project catchup", "[aria-pressed=true]").textContent).toBe("Merge");
    expect(row("project catchup").textContent).toContain("Saved");
    expect(said()).toBe("How a branch catches up: Saved");
    await click(named("project catchup", "Undo"));
    expect(inRow("project catchup", "[aria-pressed=true]").textContent).toBe("Rebase");
    expect(row("project catchup").contains(document.activeElement)).toBe(true);
  });

  it("takes a quick way back while the first change is on its way", async () => {
    await open("review");
    named("project catchup", "Merge").click();
    named("project catchup", "Rebase").click();
    await settled();
    expect(files.entry("project catchup").value).toBe("rebase");
  });

  it("offers a reset that names what comes back, and whose it is", async () => {
    files.put("person reports", "notify");
    Object.assign(files.entry("project reports"), clone(SettingEntrySchema, { ...files.entry("project reports"), value: "notify", origin: files.entry("person reports").origin }));
    files.put("project catchup", "off");
    await open("away");
    expect(row("project reports").textContent).toContain("Your default");
    expect(named("project reports", "Reset")).toBeUndefined();
    await click(inRow("project reports", "input[value=pane]"));
    unmountAll();
    await open("away");
    expect(named("project reports", "Reset").title).toBe("Back to Always notify, your default");
    unmountAll();
    await open("review");
    await click(named("project catchup", "Reset"));
    expect(document.activeElement).toBe(named("project catchup", "Undo"));
    expect(files.sent.at(-1)!.unset).toBe(true);
  });

  it("asks first under its row, by the keyboard alone", async () => {
    await open("away");
    const ci = () => inRow<HTMLInputElement>("project watch_ci", "input");
    await click(ci());
    expect(ci().checked).toBe(false);
    expect(document.activeElement?.textContent).toBe("Keep it as it is");
    expect(inRow("project watch_ci", ".f-sure").textContent).toContain("An agent will fix a red PR by itself");
    await press("Escape");
    expect(inRow("project watch_ci", ".f-sure")).toBeNull();
    expect(document.activeElement).toBe(ci());
    await click(ci());
    await click(named("project watch_ci", "Yes, change it"));
    expect(ci().checked).toBe(true);
    expect(document.activeElement).toBe(ci());
  });

  it("passes over an option without choosing it", async () => {
    files.put("project watch", "report");
    await open("away");
    const radio = (v: string) => inRow<HTMLInputElement>("project watch", `input[value=${v}]`);
    radio("report").focus();
    await press("ArrowDown");
    expect(document.activeElement).toBe(radio("finish"));
    expect(files.sent).toHaveLength(0);
    await press("Enter");
    expect(radio("report").checked).toBe(true);
    await click(named("project watch", "Keep it as it is"));
    expect(radio("report").checked).toBe(true);
    expect(document.activeElement).toBe(radio("report"));
    await click(radio("off"));
    expect(radio("off").checked).toBe(true);
  });

  it("stays disabled while the setting waits for another, and wakes with it", async () => {
    const waiting = files.entry("project day_starts");
    const why = waiting.idle;
    expect(why).not.toBe("");
    await open("days");
    const time = () => inRow<HTMLInputElement>("project day_starts", "input");
    expect(time().disabled).toBe(true);
    expect(document.getElementById(time().getAttribute("aria-describedby")!)!.textContent).toContain(why);
    waiting.idle = "";
    await click(inRow("project workdays", "input[role=switch]"));
    expect(time().disabled).toBe(false);
  });

  it("takes the person's days until one is picked, and both of two quick picks", async () => {
    await open("days");
    await click(inRow("project workdays", "input[role=switch]"));
    const day = (d: string) => inRow<HTMLInputElement>("project workdays", `[aria-label="${d}"]`);
    expect([day("Mon").checked, day("Sat").checked]).toEqual([true, false]);
    expect(row("project workdays").textContent).toContain("Your default");
    day("Mon").click();
    day("Sat").click();
    await settled();
    expect(files.entry("project workdays").value).toBe("tue, wed, thu, fri, sat");
    await click(inRow("project workdays", "input[role=switch]"));
    expect(files.entry("project workdays").value).toBe("off");
  });

  it("offers the person no speed that this project alone has", async () => {
    files.settings.paces.push(create(SettingsPaceSchema, { name: "harbour", origin: { text: "declared (main)", set: true, layer: "main" } }));
    await open("speed");
    expect(inRow("project pace", "input[value=harbour]")).not.toBeNull();
    unmountAll();
    await open("defaults");
    expect(inRow("person pace", "input[value=harbour]")).toBeNull();
    expect(inRow("person pace", "input[value=fast]")).not.toBeNull();
  });
});

describe("a typed value", () => {
  const limit = () => inRow<HTMLInputElement>("project candidates.limit", "input");

  it("stays when it is wrong, with the daemon's words under it", async () => {
    await open("tasks");
    await type(limit(), "many");
    await leaveField(limit());
    expect(limit().value).toBe("many");
    expect(limit().getAttribute("aria-invalid")).toBe("true");
    expect(document.getElementById(limit().getAttribute("aria-describedby")!.split(" ").at(-1)!)!.textContent).toContain('"many" is not a positive number');
    expect(said()).toContain('"many" is not a positive number');
    expect(q('.f-secnav a[href$="/tasks"]').textContent).toContain("has a problem");
  });

  it("is kept between sections, and asked about on the way out", async () => {
    await open("tasks");
    mount(<Leaving />);
    await type(limit(), "many");
    await leaveField(limit());
    leave("/widgets/settings/review");
    await settled();
    expect(route.value.path).toBe("/widgets/settings/review");
    leave("/widgets/settings/tasks?q=candidates");
    await settled();
    expect(route.value.q.get("q")).toBe("candidates");
    expect(limit().value).toBe("many");
    expect(atStake()).toBe("text");
    leave("/widgets/home");
    await settled();
    expect(route.value.path).toBe("/widgets/settings/tasks");
    leave("/other/settings/tasks");
    expect(route.value.path).toBe("/widgets/settings/tasks");
  });

  it("goes when half a time is left, which is no value", async () => {
    files.entry("project day_starts").idle = "";
    await open("days");
    const time = inRow<HTMLInputElement>("project day_starts", "input");
    await type(time, "");
    Object.defineProperty(time, "validity", { value: { badInput: true }, configurable: true });
    await leaveField(time);
    expect(time.value).toBe("05:00");
    expect(files.sent).toHaveLength(0);
    expect(atStake()).toBe("");
  });

  it("is kept over an edit by hand, which the row tells of", async () => {
    await open("tasks");
    await type(limit(), "20");
    files.put("project candidates.limit", "30");
    onEvent(create(EventSchema, { kind: "settings_changed" }));
    await settled(1100);
    expect(limit().value).toBe("20");
    expect(row("project candidates.limit").textContent).toContain("The file now has 30");
    await click(named("project candidates.limit", "Use the file's"));
    expect(limit().value).toBe("30");
  });
});

describe("the page", () => {
  it("shows an edit by hand, and keeps what it shows until it is read", async () => {
    await open("review");
    files.put("project catchup", "off");
    onEvent(create(EventSchema, { kind: "settings_changed" }));
    expect(inRow("project catchup", "[aria-pressed=true]").textContent).toBe("Rebase");
    await settled(1100);
    expect(inRow("project catchup", "[aria-pressed=true]").textContent).toBe("Never");
  });

  it("finds a setting by name and by what it says, in every section", async () => {
    await open("about", "?q=merge");
    const found = [...document.querySelectorAll<HTMLElement>("[data-found]")].map((x) => x.dataset.found);
    expect(found).toContain("review");
    expect(row("project merge_method")).not.toBeNull();
    expect(inRow("project catchup", ".f-seg")).not.toBeNull();
    const field = q<HTMLInputElement>(".f-secnav input");
    await type(field, "priority");
    expect(route.value.q.get("q")).toBe("priority");
    expect(q('[data-byhand="tracker.priority"]').textContent).toContain("Priority labels");
    await type(field, "zeppelin");
    expect(document.body.textContent).toContain("No setting says that");
    await type(field, "");
    expect(q("[data-section]").dataset.section).toBe("about");
  });

  it("finds what the person set in a file named like the setting", async () => {
    const e = files.put("person paces", "{mine: {demo: off}}");
    files.settings.machine.find((f) => f.name === "paces.md")!.settings.push(create(SettingSchema, { key: "paces.mine.demo", value: "off", origin: e.origin }));
    await open("", "?q=speeds");
    const mine = [...document.querySelectorAll('[data-byhand="paces"]')].map((x) => x.textContent!);
    expect(mine.some((t) => t.includes("off") && t.includes("paces.md"))).toBe(true);
  });

  it("finds what has a form, and leads to it", async () => {
    await open("", "?q=models");
    const to = (id: string) => q(`[data-formed="${id}"] a`).getAttribute("href");
    expect([to("project agents"), to("person agents")]).toEqual(["/widgets/settings/agents", "/widgets/settings/defaults"]);
  });

  it("names in Advanced what is set with no control, and its file", async () => {
    const e = files.put("project batch_env", "MY_KEY");
    files.settings.project.push(create(SettingSchema, { key: "batch_env", value: "MY_KEY", origin: e.origin }));
    await open("advanced");
    const line = q('[data-byhand="batch_env"]');
    expect(line.textContent).toContain("Extra variables");
    expect(line.textContent).toContain("MY_KEY");
    expect(line.textContent).toContain("project.md (main)");
    expect(q('[data-byhand="tracker.priority"]')).toBeNull();
    expect(q("[data-count]").textContent).toContain("1 is set");
    expect(q("[data-pace=medium]")).not.toBeNull();
  });

  it("changes nothing on another device, and says why once", async () => {
    vi.mocked(api.projects.getSettings).mockImplementation((async () => ({ settings: onDevice(await files.read()) })) as never);
    for (const slug of SLUGS) {
      const root = await open(slug);
      const live = [...root.querySelectorAll(".f-set :is(input, textarea, button)")].filter((el) => !el.matches(":disabled") && !el.closest("fieldset:disabled"));
      expect(live, slug).toEqual([]);
      expect(root.textContent!.match(/only on the computer f10 runs on\./gi), slug).toHaveLength(1);
      unmountAll();
    }
    const root = await open("", "?q=merge");
    expect(root.textContent!.match(/only on the computer f10 runs on\./gi)).toHaveLength(1);
    unmountAll();
    await open("notifications");
    expect(row("person notify").textContent).toContain("Shown only on the computer f10 runs on");
  });

  it("says a file's mistake in the words of f10 config, and why nothing in it can be changed", async () => {
    const bad = "project.md frontmatter: line 2: field nope not found";
    files.settings.problems.push(create(SettingsProblemSchema, { message: bad, error: true, file: "/x/project.md" }));
    for (const e of files.settings.entries) if (!e.person) Object.assign(e, { changeable: false, whyNot: "project.md has a mistake in it: correct it by hand first" });
    await open("review");
    expect([...document.querySelectorAll(".f-notice p")].map((p) => p.textContent)).toEqual([bad, "Project.md has a mistake in it: correct it by hand first"]);
    expect(q('.f-secnav a[href$="/advanced"]').textContent).toContain("has a problem");
    unmountAll();
    await open("devices");
    expect(document.querySelectorAll(".f-notice")).toHaveLength(1);
  });

  it("says why when the settings were not read", async () => {
    vi.mocked(api.projects.getSettings).mockRejectedValue(new Error("no such project"));
    expect((await open()).textContent).toContain("The settings were not read: no such project");
  });

  it("is a row only for a session that may read them", () => {
    expect(rows().foot.map((r) => r.page)).toEqual(["settings"]);
    caller.value = create(CallerSchema, { token: "phone", procedures: [P.now] });
    expect(Object.values(rows()).flat().map((r) => r.page)).toEqual(["home"]);
  });
});

it("names the file a value is in and whose it is", () => {
  const o = (x: object) => originWords(create(SettingSchema, { origin: x }).origin);
  expect(o({ text: "", set: true, layer: "user", file: "/home/ann/.f10/paces.md" })).toBe("paces.md (yours, for every project)");
  expect(o({ text: "", set: true, layer: "worktree", file: "/x/project.md" })).toBe("project.md (worktree)");
  expect(o({ text: "declared (edition, frontmatter)", set: true, layer: "edition" })).toBe("the edition");
  expect(o({ text: "detected" })).toBe("detected");
});
