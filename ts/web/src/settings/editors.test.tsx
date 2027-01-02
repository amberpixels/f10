import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { create } from "@bufbuild/protobuf";
import { SettingFlowStepSchema } from "../../../gen/f10/v1/projects_pb";
import { leave as leaveField, mount, press, q, settled, type, unmountAll } from "../kit/testing";
import { navigate } from "../router";
import { address, api, settingsChanged } from "../store";
import { known, knowing } from "../testing";
import { atStake } from "../unsent";
import { SettingsView } from "../views/Settings";
import { formed, onDevice, SampleFiles } from "./sample";

let files: SampleFiles;

function Page() {
  const { place } = address.value;
  return <SettingsView project="/code/widgets" section={"section" in place ? place.section : ""} />;
}

beforeEach(() => {
  files = formed(new SampleFiles());
  knowing(known("widgets"));
  vi.spyOn(api.projects, "getSettings").mockImplementation((async () => ({ settings: await files.read() })) as never);
  vi.spyOn(api.projects, "changeSetting").mockImplementation(((c: Parameters<SampleFiles["change"]>[0]) => files.change(c)) as never);
  vi.spyOn(api.projects, "checkSetting").mockImplementation(((c: Parameters<SampleFiles["check"]>[0]) => files.check(c)) as never);
});

afterEach(() => {
  unmountAll();
  vi.restoreAllMocks();
  navigate("/");
});

async function open(section: string) {
  navigate(`/widgets/settings/${section}`);
  mount(<Page />);
  await settled();
}

const form = (id: string) => q(`[data-form="${id}"]`);
const key = (id: string, text: string) => [...form(id).querySelectorAll("button")].find((b) => b.textContent!.trim() === text)!;
const steps = (id: string) => [...form(id).querySelectorAll(".step b")].map((b) => b.textContent);
const step = (id: string, i: number) => form(id).querySelectorAll<HTMLElement>(".step")[i];
const here = () => document.activeElement as HTMLElement;
async function click(el: HTMLElement) {
  el.focus();
  el.click();
  await settled();
}
/** tried waits until the change was tried, which it is a moment after the typing. */
const tried = () => settled(260);
const words = (name: string) => files.settings.entries.find((e) => e.name === name.split(".")[0] && !e.person)!.entries.find((e) => e.name === name)?.value;

const PROSE = "project flows.prose";

describe("a flow", () => {
  it("has its order changed by the keyboard alone, and each move is said", async () => {
    await open("flow");
    step(PROSE, 0).focus();
    await click(here());
    const later = key(PROSE, "Later");
    await click(later);
    expect(here()).toBe(later);
    expect(steps(PROSE)).toEqual(["Clean up", "Build", "Pull request"]);
    expect(q(".f-flowed [role=status]", form(PROSE)).textContent).toBe("Build, step 2 of 3");
    await click(later);
    await click(later);
    expect(here()).toBe(later);
    expect(later.getAttribute("aria-disabled")).toBe("true");
    expect(steps(PROSE)).toEqual(["Clean up", "Pull request", "Build"]);
    expect(files.sent).toHaveLength(0);
    await tried();
    await click(key(PROSE, "Save"));
    expect(words("flows.prose")).toBe("cleanup:prose pr implement");
    expect(here().textContent).toBe("prose");
    expect(key(PROSE, "Save")).toBeUndefined();
  });

  it("takes a new step after the open one, never past the last, and drops one", async () => {
    await open("flow");
    const id = "project flows.default";
    const add = async (name: string) => {
      await click(key(id, "Add a step"));
      const item = [...document.querySelectorAll<HTMLElement>(".f-menu .item")].find((x) => x.textContent!.trim() === name && x.closest("[data-form]") === form(id))!;
      item.dispatchEvent(new PointerEvent("pointermove", { bubbles: true, pointerType: "mouse" }));
      item.click();
      await settled(200);
    };
    await add("Demo");
    expect(steps(id).slice(-2)).toEqual(["Demo", "Finish"]);
    expect(here().textContent).toContain("Demo");
    await click(key(id, "Remove"));
    expect(steps(id)).not.toContain("Demo");
    expect(here().textContent).toContain("Finish");
  });

  it("says at the step that it cannot stand there, and Save goes to it", async () => {
    await open("flow");
    const id = "project flows.default";
    await click(step(id, 0));
    await click(key(id, "Later"));
    await tried();
    expect(step(id, 1).textContent).toContain("plan comes first");
    await click(key(id, "Save"));
    expect(files.sent).toHaveLength(0);
    expect(here()).toBe(step(id, 1));
  });

  it("draws a step no code knows by what the daemon says of it", async () => {
    const flows = files.settings.entries.find((e) => e.name === "flows")!;
    flows.steps.push(create(SettingFlowStepSchema, { name: "e2e", label: "Browser tests", about: "Clicks through.", argLabel: "Which", args: [{ value: "all", label: "All of them" }, { value: "", label: "The usual" }] }));
    files.byHand("flows.prose", [{ step: "e2e" }, { step: "pr", arg: "odd" }]);
    await open("flow");
    await click(step(PROSE, 0));
    expect(form(PROSE).textContent).toContain("Clicks through.");
    await click(q("input[value=all]", form(PROSE)));
    // an argument that no option says is kept, and can be written over
    await click(step(PROSE, 1));
    expect(q<HTMLInputElement>(".open input", form(PROSE)).value).toBe("odd");
    await tried();
    await click(key(PROSE, "Save"));
    expect(words("flows.prose")).toBe("e2e:all pr:odd");
  });

  it("is added from a copy of the usual one, with a name", async () => {
    await open("flow");
    await click(q('[data-add="flows"]'));
    const id = "project flows.+";
    const name = q<HTMLInputElement>("[data-name] input", form(id));
    expect(here()).toBe(name);
    expect(steps(id)).toEqual(steps("project flows.default"));
    await click(key(id, "Save"));
    expect(form(id).textContent).toContain("Give it a name.");
    expect(here()).toBe(name);
    await type(name, "prose");
    await tried();
    await click(key(id, "Save"));
    expect(form(id).textContent).toContain("There is a prose already.");
    await type(name, "Fast");
    await tried();
    expect(form(id).textContent).toContain('"Fast" is not a lowercase name');
    await type(name, "fast");
    await tried();
    await click(key(id, "Save"));
    expect(form(id)).toBeNull();
    expect(here().textContent).toBe("fast");
    expect(form("project flows.fast").contains(here())).toBe(true);
  });

  it("takes another name, and is taken out after a question", async () => {
    await open("flow");
    expect(key("project flows.default", "Rename")).toBeUndefined();
    expect(key("project flows.default", "Remove")).toBeUndefined();
    expect(key("project flows.default", "Reset")).toBeDefined();
    await click(key(PROSE, "Rename"));
    expect(here()).toBe(q("[data-name] input", form(PROSE)));
    await type(here() as HTMLInputElement, "text");
    await tried();
    await click(key(PROSE, "Save"));
    expect(files.sent.at(-1)).toMatchObject({ name: "flows.prose", rename: "text" });
    const id = "project flows.text";
    expect(form(id).contains(here())).toBe(true);

    files.formAsks = ["AB-1 began with the text flow."];
    await click(key(id, "Remove"));
    expect(q(".f-sure", form(id)).textContent).toContain("AB-1 began with the text flow.");
    expect(here().textContent).toBe("Keep it");
    await press("Escape");
    expect(q(".f-sure", form(id))).toBeNull();
    await click(key(id, "Remove"));
    await click(key(id, "Yes, remove it"));
    expect(form(id)).toBeNull();
    expect(here().dataset.add).toBe("flows");
  });

  it("says why it cannot go", async () => {
    vi.spyOn(files, "check").mockResolvedValue({ mistakes: [{ setting: "", step: 0, field: "", text: "batch 3 runs the prose flow" }, { setting: "untracked", step: 0, field: "", text: '"prose" names no flow' }], asks: [], notes: [] } as never);
    await open("flow");
    await click(key(PROSE, "Remove"));
    expect(form(PROSE).textContent).toContain('batch 3 runs the prose flow untracked: "prose" names no flow');
    expect(q(".f-sure", form(PROSE))).toBeNull();
  });

  it("asks before it is saved where a run would now merge", async () => {
    files.formAsks = ["A run will now merge its PR by itself."];
    await open("flow");
    await click(step(PROSE, 0));
    await click(key(PROSE, "Later"));
    await tried();
    await click(key(PROSE, "Save"));
    expect(q(".f-sure", form(PROSE)).textContent).toContain("A run will now merge");
    await click(key(PROSE, "Yes, save it"));
    expect(words("flows.prose")).toBe("cleanup:prose implement pr");
  });

  it("is kept between sections and beside another draft, and asked about on the way out", async () => {
    await open("flow");
    await click(step(PROSE, 0));
    await click(key(PROSE, "Later"));
    await click(step("project flows.default", 1));
    await click(key("project flows.default", "Remove"));
    navigate("/widgets/settings/agents");
    await settled();
    expect(atStake()).toBe("text");
    navigate("/widgets/settings/flow");
    await settled();
    expect(steps(PROSE)[0]).toBe("Clean up");
    await tried();
    await click(key(PROSE, "Save"));
    expect(key("project flows.default", "Save")).toBeDefined();
    await click(key("project flows.default", "Put it back"));
    expect(atStake()).toBe("");
  });

  it("keeps the draft over an edit by hand, and says so", async () => {
    await open("flow");
    await click(step(PROSE, 0));
    await click(key(PROSE, "Later"));
    files.byHand("flows.prose", [{ step: "pr" }]);
    await tried();
    await click(key(PROSE, "Save"));
    expect(form(PROSE).textContent).toContain("It changed in the file since you began.");
    await click(key(PROSE, "Use the file's"));
    expect(steps(PROSE)).toEqual(["Pull request"]);
  });
});

describe("what somebody took out of the file while it was changed here", () => {
  it.each([
    ["Save mine", "cleanup:prose implement pr"],
    ["Use the file's", undefined],
  ])("stays in sight until %s", async (choice, then) => {
    await open("flow");
    await click(step(PROSE, 0));
    await click(key(PROSE, "Later"));
    const flows = files.settings.entries.find((e) => e.name === "flows")!;
    files.byHand("services.web", { command: "x" });
    flows.entries = flows.entries.filter((e) => e.name !== "flows.prose");
    files.settings.flows = files.settings.flows.filter((f) => f.name !== "prose");
    settingsChanged.value++;
    await tried();
    expect(form(PROSE).textContent).toContain("It was taken out of the file since you began.");
    expect(steps(PROSE)[0]).toBe("Clean up");
    await click(key(PROSE, choice));
    await tried();
    expect(words("flows.prose")).toBe(then);
    expect(atStake()).toBe("");
    expect(!!form(PROSE)).toBe(!!then);
  });
});

describe("the models", () => {
  const cell = (id: string, row: string, part: string) => q(`[data-form="${id}"] [data-model="${row}"] [data-part="${part}"]`);
  const shown = (id: string, row: string) => ["model", "effort"].map((p) => q(".f-select .v", cell(id, row, p)).textContent);
  const pick = async (id: string, row: string, part: string, label: string) => {
    await click(q(".f-select button", cell(id, row, part)));
    const opt = [...cell(id, row, part).querySelectorAll<HTMLElement>(".opt")].find((o) => o.querySelector(".what")!.textContent === label)!;
    opt.dispatchEvent(new PointerEvent("pointermove", { bubbles: true, pointerType: "mouse" }));
    opt.click();
    await settled();
  };
  const HERE = "project agents";

  it("show whose each row is, and Same for one nobody set", async () => {
    await open("agents");
    expect(shown(HERE, "default")).toEqual(["Opus", "High"]);
    expect(q(`[data-form="${HERE}"] [data-model=default] .src`).textContent).toBe("Your default");
    expect(shown(HERE, "review")).toEqual(["Opus", "Most"]);
    expect(q(`[data-form="${HERE}"] [data-model=review] .src`).textContent).toBe("Reset");
    expect(shown(HERE, "judge")).toEqual(["Same", "Same"]);
  });

  it("copy the other half of a borrowed row, because the project's replaces it whole", async () => {
    await open("agents");
    await pick(HERE, "default", "effort", "Low");
    await tried();
    await click(key(HERE, "Save"));
    expect(JSON.parse(files.sent.at(-1)!.value)).toEqual({ review: { model: "opus", effort: "max" }, default: { model: "opus", effort: "low" } });
  });

  it("go back to yours, and the last one out takes the map out", async () => {
    await open("agents");
    await click(q(`[data-form="${HERE}"] [data-model=review] .f-setkey`));
    expect(shown(HERE, "review")).toEqual(["Same", "Same"]);
    await tried();
    await click(key(HERE, "Save"));
    expect(files.sent.at(-1)).toMatchObject({ name: "agents", person: false, unset: true });
  });

  it("take a model by its full name", async () => {
    await open("agents");
    await pick(HERE, "judge", "model", "Another");
    const field = q<HTMLInputElement>("input[type=text]:not([role])", cell(HERE, "judge", "model"));
    await type(field, "claude-opus-5");
    await leaveField(field);
    expect(shown(HERE, "judge")).toEqual(["claude-opus-5", "Same"]);
  });

  it("are the person's own in their part", async () => {
    await open("defaults");
    const id = "person agents";
    expect(shown(id, "cleanup")).toEqual(["Haiku", "Same"]);
    await pick(id, "cleanup", "model", "Same");
    await tried();
    await click(key(id, "Save"));
    expect(files.sent.at(-1)).toMatchObject({ person: true, value: '{"default":{"model":"opus","effort":"high"}}' });
  });
});

describe("an app", () => {
  it("is called that in its section, with the form for a new one open", async () => {
    await open("apps");
    await click(q('[data-add="services"]'));
    const section = q('[data-section="apps"]');
    const labels = [...section.querySelectorAll("*")].flatMap((e) => ["aria-label", "title", "placeholder"].map((a) => e.getAttribute(a) ?? ""));
    const words = [section.textContent, ...labels].join("\n");
    expect(q("h2", section).textContent).toBe("Apps");
    expect(words).toContain("A new app");
    expect(words).toContain("the app listens on no port");
    expect(words).not.toMatch(/server/i);
  });

  const WEB = "project services.web";
  const part = (id: string, name: string) => q(`[data-form="${id}"] [data-part="${name}"]`);

  it("has a control for each part, and keeps what has none", async () => {
    await open("apps");
    expect(form(WEB).textContent).toContain("Kept as it is in the file: extra variables.");
    expect(part(WEB, "port_base")).not.toBeNull();
    expect(part("project services.worker", "port_base")).toBeNull();
    await type(q("input", part(WEB, "dir")), "app");
    await tried();
    await click(key(WEB, "Save"));
    expect(JSON.parse(files.sent.at(-1)!.value)).toEqual({ command: "bin/dev -p $PORT", port: "task", env: { RAILS_ENV: "development" }, dir: "app" });
  });

  it("says at the part what is wrong", async () => {
    await open("apps");
    await click([...part(WEB, "scope").querySelectorAll("button")].at(-1)!);
    await tried();
    expect(part(WEB, "port").textContent).toContain("a shared one has none");
    await click(key(WEB, "Save"));
    expect(files.sent).toHaveLength(0);
    expect(part(WEB, "port").contains(here())).toBe(true);
  });

  it("is added, and its command is asked for", async () => {
    await open("apps");
    await click(q('[data-add="services"]'));
    const id = "project services.+";
    await type(q("[data-name] input", form(id)), "api");
    await tried();
    expect(part(id, "command").textContent).toContain("command: is missing");
    await type(q("input", part(id, "command")), "bin/api");
    await tried();
    await click(key(id, "Save"));
    expect(files.sent.at(-1)).toMatchObject({ name: "services.api", value: '{"command":"bin/api"}' });
    expect(form("project services.api").contains(here())).toBe(true);
  });
});

it("shows another device the flows and no form", async () => {
  files.settings = onDevice(files.settings);
  await open("flow");
  expect(document.querySelectorAll("[data-form]")).toHaveLength(0);
  expect(document.querySelectorAll(".f-flowsteps").length).toBeGreaterThan(1);
});

it("shows a form nobody can save as it is, with the reason once", async () => {
  for (const e of files.settings.entries) for (const x of [e, ...e.entries]) Object.assign(x, { changeable: false, whyNot: "project.md has a mistake in it" });
  await open("flow");
  expect(document.body.textContent!.split("Project.md has a mistake in it")).toHaveLength(2);
  expect(key(PROSE, "Add a step")).toBeUndefined();
  expect(q('[data-add="flows"]')).toBeNull();
});
