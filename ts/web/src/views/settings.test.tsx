import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import { EventSchema } from "../../../gen/f10/v1/events_pb";
import { type Settings, SettingsSchema } from "../../../gen/f10/v1/projects_pb";
import { P } from "../api";
import { mount, settled, unmountAll } from "../kit/testing";
import { navigate } from "../router";
import { caller } from "../session";
import { countLine, originWords } from "../settings/model";
import { tabs } from "../shell/pages";
import { api, onEvent } from "../store";
import { known, knowing } from "../testing";
import { SettingsView } from "./Settings";

const MAIN = "/code/widgets/.f10/instructions/project.md";
const PACES = "/home/ann/.f10/paces.md";

const main = { text: "declared (main, frontmatter)", set: true, layer: "main", file: MAIN };
const mine = { text: `declared (user, ${PACES})`, set: true, layer: "user", file: PACES };
const byDefault = { text: "default" };

const settings = (o: MessageInitShape<typeof SettingsSchema> = {}): Settings =>
  create(SettingsSchema, {
    whole: true,
    layers: [
      { label: "edition", file: "" },
      { label: "main", file: MAIN },
    ],
    project: [
      { key: "watch_ci", value: "on", about: "Sends a red PR to its agent", group: "The daemon", origin: main },
      { key: "catchup", value: "rebase", about: "How a branch catches up", group: "Review and merge", origin: byDefault },
      { key: "flows", value: "default: plan implement review:local pr", about: "The steps", group: "Flows", origin: main },
      { key: "paces.ultra.plan", value: "off", group: "Flows", origin: byDefault },
      { key: "ceiling.review", value: "rounds 1", about: "The most any pace may do", group: "Flows", origin: main },
    ],
    flows: [{ name: "default", steps: ["plan", "implement", "review:local", "pr"] }],
    paces: [
      { name: "medium", default: true, origin: { text: "built-in" } },
      { name: "plain", origin: main },
      { name: "mine", changes: [{ key: "demo", value: "off", origin: mine }] },
      {
        name: "ultra",
        changes: [
          { key: "plan", value: "off", origin: { text: "built-in" } },
          { key: "review", value: "by local, depth light", origin: { text: "built-in" } },
        ],
      },
    ],
    sections: [
      { key: "Verify", value: "`just test`", origin: main },
      { key: "Roles", origin: { text: "absent" } },
    ],
    machine: [
      { name: "paces.md", path: PACES, about: "Your own paces", exists: true, settings: [{ key: "paces.mine.demo", value: "off", origin: mine, overridden: true }] },
      { name: "board.md", path: "/home/ann/.f10/board.md", about: "What the board reads" },
      { name: "remote/config.json", path: "/x", about: "The listener", exists: true, settings: [{ key: "port", value: "7410", origin: byDefault }] },
    ],
    ...o,
  });

function answer(s: Settings) {
  return vi.spyOn(api.projects, "getSettings").mockResolvedValue({ settings: s } as never);
}

async function open(address = "/widgets/settings") {
  navigate(address);
  const root = mount(<SettingsView project="/code/widgets" />);
  await settled();
  return root;
}

const row = (key: string) => document.querySelector<HTMLElement>(`[data-setting="${key}"]`);
const key = (word: string) => [...document.querySelectorAll("button")].find((b) => b.textContent === word)!;

beforeEach(() => {
  knowing(known("widgets"));
  caller.value = create(CallerSchema, { local: true });
});

afterEach(() => {
  unmountAll();
  vi.restoreAllMocks();
  caller.value = null;
  navigate("/");
});

describe("the settings page", () => {
  it("draws each setting with its value and where it is from", async () => {
    answer(settings());
    const root = await open();
    expect(row("watch_ci")!.querySelector(".value")!.textContent).toBe("on");
    expect(row("watch_ci")!.querySelector(".origin")!.textContent).toBe("project.md (main)");
    expect(row("watch_ci")!.querySelector<HTMLElement>(".origin")!.title).toBe(MAIN);
    expect(row("catchup")!.querySelector(".origin")!.textContent).toBe("default");
    expect(root.textContent).toContain("3 of 5 settings are set in a file.");
    expect([...root.querySelectorAll(".f-setpath code")].map((c) => c.textContent)).toEqual([MAIN, PACES, "/home/ann/.f10/board.md", "/x"]);
    expect(row("paces.mine.demo")!.textContent).toContain("This project sets its own");
    expect(row("Roles")).toBeNull();
    // nothing on the page writes
    expect(root.querySelector("input, textarea, select, form")).toBeNull();
  });

  it("draws a flow as its steps and a pace as what it changes", async () => {
    answer(settings());
    const root = await open();
    const steps = [...root.querySelectorAll('[data-flow="default"] li')].map((l) => [...l.querySelectorAll("span, small")].map((x) => x.textContent).join(":"));
    expect(steps).toEqual(["plan", "implement", "review:local", "pr"]);
    const pace = (name: string) => root.querySelector(`[data-pace="${name}"]`)!;
    expect(pace("medium").textContent).toBe("medium taken when a run names noneChanges nothing: every flow runs as written. built-in");
    expect([...pace("ultra").querySelectorAll("li > span")].map((x) => x.textContent)).toEqual(["Skips plan", "review: by local, depth light"]);
    expect(row("flows")).toBeNull();
    expect(row("ceiling.review")!.querySelector(".value")!.textContent).toBe("rounds 1");
  });

  it("shows only what is set in a file, and keeps that in the address", async () => {
    answer(settings());
    const root = await open();
    key("Set in a file").click();
    await settled();
    expect(location.search).toContain("set=1");
    expect(row("watch_ci")).not.toBeNull();
    expect(row("catchup")).toBeNull();
    expect(row("port")).toBeNull();
    expect([...root.querySelectorAll<HTMLElement>("[data-pace]")].map((p) => p.dataset.pace)).toEqual(["plain", "mine"]);
    expect([...root.querySelectorAll<HTMLElement>("[data-file]")].map((f) => f.dataset.file)).toEqual(["paces.md"]);
    key("All").click();
    await settled();
    expect(location.search).not.toContain("set=");
    expect(row("catchup")).not.toBeNull();
  });

  it("shows a problem in the CLI's words, once", async () => {
    const said = `${PACES}: paces.mine: nope is not a step`;
    answer(
      settings({
        problems: [
          { message: "project.md frontmatter: line 2: field nope not found", error: true, file: MAIN },
          { message: said, error: true, file: PACES },
        ],
        machine: [{ name: "paces.md", path: PACES, about: "Your own paces", exists: true, problems: [{ message: said, file: PACES }] }],
      }),
    );
    const root = await open();
    expect([...root.querySelectorAll(".f-notice p")].map((p) => p.textContent)).toEqual(["project.md frontmatter: line 2: field nope not found", said]);
    expect(root.querySelector('[data-file="paces.md"]')!.textContent).toContain("shown at the top");
  });

  it("says what stays on f10's machine, and offers no path there", async () => {
    answer(
      settings({
        whole: false,
        layers: [{ label: "main", file: "project.md" }],
        project: [{ key: "verify", about: "The commands", group: "Review and merge", withheld: true, origin: { text: "declared (main)", set: true, layer: "main", file: "project.md" } }],
        problems: [{ error: true, file: "project.md" }],
        machine: [{ name: "board.md", about: "What the board reads", exists: true, settings: [{ key: "groups", withheld: true, count: 2, origin: { text: "", set: true, layer: "user", file: "board.md" } }] }],
      }),
    );
    const root = await open();
    expect(row("verify")!.textContent).toContain("Shown only on the computer f10 runs on");
    expect(row("groups")!.querySelector(".name")!.textContent).toBe("groups 2");
    expect(root.querySelector(".f-notice p")!.textContent).toContain("project.md has a problem.");
    expect(root.textContent).toContain("every command but those under services say");
    expect(root.querySelector(".f-setpath")).toBeNull();
  });

  it("reads again when a settings file changed, and keeps what it shows until then", async () => {
    const read = answer(settings());
    await open();
    const asked = read.mock.calls.length;
    let give = (_: unknown) => {};
    read.mockReturnValue(new Promise((done) => (give = done)) as never);
    onEvent(create(EventSchema, { kind: "settings_changed" }));
    await settled(1100);
    expect(read.mock.calls.length).toBe(asked + 1);
    expect(row("watch_ci")!.querySelector(".value")!.textContent).toBe("on");
    give({ settings: settings({ project: [{ key: "watch_ci", value: "off", origin: main }] }) });
    await settled();
    expect(row("watch_ci")!.querySelector(".value")!.textContent).toBe("off");
  });

  it("says why when the settings were not read", async () => {
    vi.spyOn(api.projects, "getSettings").mockRejectedValue(new Error("no such project"));
    expect((await open()).textContent).toContain("The settings were not read: [unknown] no such project".replace("[unknown] ", ""));
  });

  it("is a tab only for a session that may read them", () => {
    expect(tabs().at(-1)!.page).toBe("settings");
    caller.value = create(CallerSchema, { token: "phone", procedures: [P.now] });
    expect(tabs().map((t) => t.page)).toEqual(["now"]);
  });
});

describe("the words", () => {
  it("name the file and whose it is", () => {
    const o = (x: object) => originWords(settings({ project: [{ key: "k", origin: x }] }).project[0]!.origin);
    expect(o(mine)).toBe("paces.md (yours, for every project)");
    expect(o({ ...main, layer: "worktree" })).toBe("project.md (worktree)");
    expect(o({ text: "declared (edition, frontmatter)", set: true, layer: "edition" })).toBe("the edition");
    expect(o({ text: "detected" })).toBe("detected");
    expect(countLine(settings({ project: [] }))).toContain("0 of 0");
  });
});
