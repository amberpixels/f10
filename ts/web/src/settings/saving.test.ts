import { beforeEach, describe, expect, it, vi } from "vitest";

import { SampleFiles } from "./sample";
import { Saving } from "./saving";

let files: SampleFiles;
let saving: Saving;
const settle = () => new Promise((r) => setTimeout(r, 5));
const value = (id: string) => saving.entry(id)!.value;
/** by hand is an edit of the file the page has not read yet. */
const byHand = (id: string, to: string) => files.put(id, to);

const CI = "project watch_ci";
const LIMIT = "project candidates.limit";
const CATCHUP = "project catchup";

beforeEach(async () => {
  files = new SampleFiles();
  saving = new Saving({ read: () => files.read(), change: (c) => files.change(c) });
  await saving.read();
});

describe("a change", () => {
  it("is saved, said and taken back", async () => {
    saving.change(CATCHUP, { value: "merge" });
    expect(value(CATCHUP)).toBe("rebase");
    await settle();
    expect(value(CATCHUP)).toBe("merge");
    expect(saving.said.value).toBe("How a branch catches up: Saved");
    saving.undo(CATCHUP);
    await settle();
    expect(files.sent.at(-1)).toMatchObject({ unset: true, value: "" });
    expect(value(CATCHUP)).toBe("rebase");
    expect(saving.said.value).toBe("How a branch catches up: Undone");
    expect(saving.row(CATCHUP).saved).toBeUndefined();
  });

  it("takes back a value the file had, and not only a missing one", async () => {
    byHand(CATCHUP, "off");
    await saving.read();
    saving.change(CATCHUP, { value: "merge" });
    await settle();
    saving.undo(CATCHUP);
    await settle();
    expect(value(CATCHUP)).toBe("off");
  });

  it("waits for the one before it in the same file, and not for one in another", async () => {
    const order: string[] = [];
    let let1 = () => {};
    const change = files.change;
    vi.spyOn(files, "change").mockImplementation(async (c) => {
      order.push(c.name);
      if (c.name === "catchup") await new Promise<void>((r) => (let1 = r));
      return change(c);
    });
    saving.change(CATCHUP, { value: "merge" });
    saving.change("project debug", { value: "off" });
    saving.change("person remote.local_port", { value: "7500" });
    await settle();
    expect(order).toEqual(["catchup", "remote.local_port"]);
    let1();
    await settle();
    expect(order).toEqual(["catchup", "remote.local_port", "debug"]);
    expect([value(CATCHUP), value("project debug"), value("person remote.local_port")]).toEqual(["merge", "off", "7500"]);
    expect(files.sent.every((c) => !c.agreed)).toBe(true);
  });

  it("goes again when only something else in the file changed", async () => {
    byHand("project debug", "off");
    saving.change(CATCHUP, { value: "merge" });
    await settle();
    expect(files.sent).toHaveLength(2);
    expect(value(CATCHUP)).toBe("merge");
    // the read after it brings the other one
    expect(value("project debug")).toBe("off");
  });

  it("is not made over an edit of the same setting", async () => {
    byHand(CATCHUP, "off");
    saving.change(CATCHUP, { value: "merge" });
    await settle();
    expect(files.entry(CATCHUP).value).toBe("off");
    expect(value(CATCHUP)).toBe("off");
    expect(saving.row(CATCHUP).error).toContain("changed in the file meanwhile");
  });

  it("loses its undo once somebody writes the setting again", async () => {
    saving.change(CATCHUP, { value: "merge" });
    await settle();
    byHand(CATCHUP, "off");
    await saving.read();
    expect(saving.row(CATCHUP).saved).toBeUndefined();
  });

  it("is not undone by a read that began before it", async () => {
    let give = () => {};
    const old = await files.read();
    vi.spyOn(files, "read").mockImplementationOnce(() => new Promise((r) => (give = () => r(old))));
    const late = saving.read();
    saving.change(CATCHUP, { value: "merge" });
    await settle();
    give();
    await late;
    expect(value(CATCHUP)).toBe("merge");
  });
});

describe("a question", () => {
  const ask = async () => {
    saving.change(CI, { value: "on" });
    await settle();
    return saving.row(CI).ask;
  };

  it("leaves the setting as it is until the yes", async () => {
    expect((await ask())?.words).toEqual(["An agent will fix a red PR by itself, and push the fix."]);
    expect(value(CI)).toBe("off");
    saving.yes(CI);
    await settle();
    expect(value(CI)).toBe("on");
    expect(files.sent.at(-1)!.agreed).toBe(true);
  });

  it("is forgotten after a no", async () => {
    await ask();
    saving.no(CI);
    await settle();
    expect(saving.row(CI).ask).toBeUndefined();
    expect(value(CI)).toBe("off");
  });

  it("holds up no other change", async () => {
    await ask();
    saving.change(CATCHUP, { value: "merge" });
    await settle();
    expect(value(CATCHUP)).toBe("merge");
  });

  it("is asked anew when the file changed, since a yes is for the words that were read", async () => {
    await ask();
    byHand("project debug", "off");
    files.asks = ["A run will now merge its PR by itself."];
    saving.yes(CI);
    await settle();
    expect(value(CI)).toBe("off");
    expect(files.sent.some((c) => c.agreed && c.mark === files.settings.marks.find((m) => m.file === files.entry(CI).writes)!.mark)).toBe(false);
    expect(saving.row(CI).ask?.words).toHaveLength(2);
    saving.yes(CI);
    await settle();
    expect(value(CI)).toBe("on");
  });

  it("is asked anew after another change of the page's own too", async () => {
    await ask();
    saving.change(CATCHUP, { value: "merge" });
    await settle();
    saving.yes(CI);
    await settle();
    expect(value(CI)).toBe("off");
    expect(saving.row(CI).ask).toBeDefined();
  });
});

describe("typed text", () => {
  it("stays when it is refused, and is not sent again as it is", async () => {
    saving.type(LIMIT, "many");
    saving.commit(LIMIT);
    await settle();
    expect(saving.row(LIMIT)).toMatchObject({ draft: "many", error: 'candidates.limit: "many" is not a positive number' });
    expect(saving.unsaved()).toBe(true);
    saving.commit(LIMIT);
    await settle();
    expect(files.sent).toHaveLength(1);
    saving.type(LIMIT, "20");
    expect(saving.row(LIMIT).error).toBeUndefined();
    saving.commit(LIMIT);
    await settle();
    expect(value(LIMIT)).toBe("20");
    expect(saving.unsaved()).toBe(false);
  });

  it("is kept over an edit by hand until the person says whose counts", async () => {
    saving.type(LIMIT, "20");
    byHand(LIMIT, "30");
    await saving.read();
    expect(saving.conflict(LIMIT)).toBe(true);
    expect(saving.said.value).toContain("Candidates listed: It changed in the file while you typed. The file now has 30.");
    saving.said.value = "";
    saving.commit(LIMIT);
    await settle();
    expect(saving.said.value).toContain("The file now has 30");
    expect(files.sent).toHaveLength(0);
    saving.keepMine(LIMIT);
    await settle();
    expect(value(LIMIT)).toBe("20");

    saving.type(LIMIT, "40");
    byHand(LIMIT, "50");
    await saving.read();
    saving.useFile(LIMIT);
    expect(saving.row(LIMIT).draft).toBeUndefined();
    expect(value(LIMIT)).toBe("50");
  });

  it("meets an edit the page had not read as the same question", async () => {
    saving.type(LIMIT, "20");
    byHand(LIMIT, "30");
    saving.commit(LIMIT);
    await settle();
    expect(value(LIMIT)).toBe("30");
    expect(saving.row(LIMIT).draft).toBe("20");
    expect(saving.conflict(LIMIT)).toBe(true);
    expect(saving.said.value).toContain("The file now has 30");
  });

  it("is let go once it is typed back to what the file has", async () => {
    saving.type(LIMIT, "20");
    saving.type(LIMIT, "50");
    expect(saving.unsaved()).toBe(false);
    byHand(LIMIT, "30");
    await saving.read();
    expect(saving.conflict(LIMIT)).toBe(false);
  });

  it("can be sent again when the daemon gave no answer", async () => {
    vi.spyOn(files, "change").mockRejectedValueOnce(new Error("connection refused"));
    saving.type(LIMIT, "20");
    saving.commit(LIMIT);
    await settle();
    expect(saving.row(LIMIT)).toMatchObject({ draft: "20", again: { value: "20" } });
    saving.change(LIMIT, saving.row(LIMIT).again!);
    await settle();
    expect(value(LIMIT)).toBe("20");
  });
});
