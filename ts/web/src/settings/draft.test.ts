import { beforeEach, describe, expect, it, vi } from "vitest";

import { Forms, ownRows, type Subject, textOf } from "./draft";
import { keyed, partsOf, type StepPart } from "./parts";
import { formed, SampleFiles } from "./sample";
import { Saving } from "./saving";

let files: SampleFiles;
let saving: Saving;
let forms: Forms;
const settle = () => new Promise((r) => setTimeout(r, 8));
const map = (name: string, person = false) => saving.settings.value!.entries.find((e) => e.name === name && e.person === person)!;
const flow = (name: string) => map("flows").entries.find((e) => e.name === `flows.${name}`);
const words = (name: string) => flow(name)?.value;

function subject(name: string): Subject {
  const e = flow(name);
  return { id: `project flows.${name}`, name: e?.name ?? "", under: "flows", person: false, file: map("flows").writes, label: name, was: textOf(e) };
}
const PROSE = "project flows.prose";
let from: StepPart[];
const edit = (steps: Omit<StepPart, "k">[], called?: string) => forms.edit(subject("prose"), from, { value: keyed(steps), ...(called !== undefined && { called }) });

beforeEach(async () => {
  files = formed(new SampleFiles());
  saving = new Saving({ read: () => files.read(), change: (c) => files.change(c) });
  forms = new Forms(saving, (c) => files.check(c), 0);
  await saving.read();
  from = keyed(partsOf(flow("prose"), []));
});

describe("a draft", () => {
  it("is in no file before Save, then goes whole and with no mark of the page's own", async () => {
    edit([{ step: "implement" }, { step: "pr" }]);
    await settle();
    expect(files.sent).toHaveLength(0);
    expect(forms.unsaved()).toBe(true);
    expect(await forms.save(PROSE)).toBe(true);
    expect(files.sent.at(-1)).toMatchObject({ name: "flows.prose", value: '[{"step":"implement"},{"step":"pr"}]', unset: false, rename: "" });
    expect(words("prose")).toBe("implement pr");
    expect(forms.unsaved()).toBe(false);
    expect(saving.said.value).toBe("prose: Saved");
  });

  it("is none once it is as it began", () => {
    edit([{ step: "pr" }]);
    forms.edit(subject("prose"), from, { value: [...from] });
    expect(forms.unsaved()).toBe(false);
  });

  it("shows what the newest try found, whichever answers last", async () => {
    const answers: (() => void)[] = [];
    const check = files.check;
    vi.spyOn(files, "check").mockImplementation(async (c) => {
      await new Promise<void>((r) => answers.push(r));
      return check(c);
    });
    edit([{ step: "implement" }, { step: "plan" }]);
    await settle();
    edit([{ step: "implement" }]);
    await settle();
    answers[1]();
    await settle();
    answers[0]();
    await settle();
    expect(forms.draft(PROSE)!.mistakes).toEqual([]);
  });

  it("is not sent while it is wrong, and says where", async () => {
    edit([{ step: "implement" }, { step: "plan" }]);
    await settle();
    expect(forms.draft(PROSE)!.mistakes[0]).toMatchObject({ setting: "flows.prose", step: 2 });
    expect(await forms.save(PROSE)).toBe(false);
    expect(files.sent).toHaveLength(0);
  });

  it("is tried anew by Save, so a value just corrected is saved", async () => {
    edit([{ step: "implement" }, { step: "plan" }]);
    await settle();
    // the answer to this one is not here yet when Save is pressed
    edit([{ step: "implement" }]);
    expect(forms.draft(PROSE)!.mistakes).toHaveLength(1);
    expect(await forms.save(PROSE)).toBe(true);
    expect(words("prose")).toBe("implement");
  });

  it("is tried again when something else is saved, which can have settled it", async () => {
    const check = vi.spyOn(files, "check").mockResolvedValueOnce({ mistakes: [{ setting: "flows.prose", step: 0, field: "", text: "both take port 3001" }], asks: [], notes: [] } as never);
    edit([{ step: "implement" }]);
    await settle();
    expect(forms.draft(PROSE)!.mistakes).toHaveLength(1);
    files.byHand("services.web", { command: "x" });
    await saving.read();
    await settle();
    expect(check).toHaveBeenCalledTimes(2);
    expect(forms.draft(PROSE)!.mistakes).toEqual([]);
  });

  it("leaves what the daemon notes with the form under its new name", async () => {
    const change = files.change;
    vi.spyOn(files, "change").mockImplementation(async (c) => ({ ...(await change(c)), notes: ["a branch still names it"] }));
    edit([{ step: "implement" }], "text");
    expect(await forms.save(PROSE)).toBe(true);
    expect(forms.notes.value.get("project flows.text")).toEqual(["a branch still names it"]);
  });

  it("takes the places from the refusal when no try was answered", async () => {
    vi.spyOn(files, "check").mockRejectedValue(new Error("no answer"));
    edit([{ step: "implement" }, { step: "plan" }]);
    expect(await forms.save(PROSE)).toBe(false);
    expect(forms.draft(PROSE)!.mistakes[0].step).toBe(2);
    expect(forms.draft(PROSE)!.busy).toBe(false);
  });

  it("can be sent again after a failure that is not of its value", async () => {
    vi.spyOn(files, "change").mockRejectedValueOnce(new Error("busy"));
    edit([{ step: "implement" }]);
    expect(await forms.save(PROSE)).toBe(false);
    expect(forms.draft(PROSE)!.failed).toContain("busy");
    expect(await forms.save(PROSE)).toBe(true);
  });

  it("asks first, and a yes is for the file as it was then", async () => {
    files.formAsks = ["A run will now merge."];
    edit([{ step: "implement" }]);
    expect(await forms.save(PROSE)).toBe(false);
    expect(forms.draft(PROSE)!.ask!.words).toEqual(["A run will now merge."]);
    files.byHand("services.web", { command: "x" });
    // the question is put again, because the file is another one
    expect(await forms.yes(PROSE)).toBe(false);
    expect(forms.draft(PROSE)!.ask).toBeDefined();
    expect(await forms.yes(PROSE)).toBe(true);
    expect(words("prose")).toBe("implement");
  });
});

describe("a file that changed meanwhile", () => {
  it("takes the draft when only something else changed", async () => {
    edit([{ step: "implement" }]);
    files.byHand("services.web", { command: "x" });
    expect(await forms.save(PROSE)).toBe(true);
  });

  it("keeps the draft, and Save mine or Use the file's settles it", async () => {
    edit([{ step: "implement" }]);
    files.byHand("flows.prose", [{ step: "pr" }]);
    expect(await forms.save(PROSE)).toBe(false);
    await settle();
    expect(words("prose")).toBe("pr");
    expect(forms.conflict(forms.draft(PROSE)!, flow("prose"))).toBe(true);
    forms.keepMine(PROSE, flow("prose"));
    await settle();
    expect(words("prose")).toBe("implement");
  });

  it("is seen in a map too, whose own text says nothing", async () => {
    const e = map("agents");
    const s: Subject = { id: "project agents", name: "agents", under: "", person: false, file: e.writes, label: "Models", was: textOf(e) };
    forms.edit(s, {}, { value: { judge: { model: "opus" } } });
    files.byHand("agents", { review: { model: "haiku" } });
    expect(await forms.save("project agents")).toBe(false);
    expect(ownRows(map("agents")).map((x) => x.value)).toEqual(["haiku"]);
  });
});

describe("a name", () => {
  it("is asked for, and is none that is taken", async () => {
    forms.edit<StepPart[]>(subject("+"), undefined, { value: keyed([{ step: "implement" }]), called: "" });
    const id = "project flows.+";
    expect(await forms.save(id, ["prose"])).toBe(false);
    expect(forms.draft(id)!.mistakes[0].text).toBe("Give it a name.");
    forms.edit(subject("+"), undefined, { called: "prose" });
    expect(await forms.save(id, ["prose"])).toBe(false);
    forms.edit(subject("+"), undefined, { called: " fast " });
    expect(await forms.save(id, ["prose"])).toBe(true);
    expect(files.sent.at(-1)).toMatchObject({ name: "flows.fast", rename: "" });
  });

  it("goes with the steps in one change", async () => {
    edit([{ step: "implement" }], "text");
    expect(await forms.save(PROSE)).toBe(true);
    expect(files.sent.at(-1)).toMatchObject({ name: "flows.prose", rename: "text" });
    expect([words("prose"), words("text")]).toEqual([undefined, "implement"]);
  });
});

it("takes a setting out once it is agreed to, with what the daemon asks", async () => {
  files.formAsks = ["AB-1 began with it."];
  await forms.remove(subject("prose"));
  expect(forms.going.value.get(PROSE)).toMatchObject({ busy: false, words: ["AB-1 began with it."] });
  forms.stay(PROSE);
  expect(files.sent).toHaveLength(0);
  await forms.remove(subject("prose"));
  expect(await forms.removeNow(PROSE)).toBe(true);
  expect(files.sent.at(-1)).toMatchObject({ unset: true, agreed: true });
  expect(words("prose")).toBeUndefined();
});

it("takes a map with nothing left out of its file", async () => {
  const e = map("agents");
  forms.edit({ id: "project agents", name: "agents", under: "", person: false, file: e.writes, label: "Models", was: textOf(e) }, { review: {} }, { value: {} });
  expect(await forms.save("project agents")).toBe(true);
  expect(files.sent.at(-1)).toMatchObject({ unset: true, value: "" });
});
