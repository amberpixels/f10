import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { render } from "preact";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { AskSchema, QuestionSchema } from "../../../gen/agents/v1/asks_pb";
import {
  ArtifactKind,
  ArtifactSchema,
  CardActionKind,
  CardActionSchema,
  TaskCardSchema,
} from "../../../gen/f10/v1/artifacts_pb";
import { PrRefSchema } from "../../../gen/f10/v1/board_pb";
import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import {
  CheckSchema,
  FinishPreviewSchema,
  FinishResponseSchema,
  ForwardResponseSchema,
  GetRunStatusResponseSchema,
  HeadChecksSchema,
  ResumeResponseSchema,
  StartMode,
  StartResponseSchema,
} from "../../../gen/f10/v1/runs_pb";
import { TaskRefSchema } from "../../../gen/f10/v1/tasks_pb";
import { P as procs, refusal } from "../api";
import { caller, forgetToken } from "../session";
import { api, openAsks } from "../store";
import { Actions, offered, taskAsks, whyNot } from "./Actions";

const P = "github.com/acme/widgets";

function mount(node: preact.ComponentChild) {
  const root = document.createElement("div");
  document.body.append(root);
  render(node, root);
  return root;
}

const tick = () => new Promise((r) => setTimeout(r));

const action = (kind: CardActionKind, command = "") => create(CardActionSchema, { kind, command });

const card = (...kinds: CardActionKind[]) =>
  create(TaskCardSchema, {
    task: create(TaskRefSchema, { id: "FT-2", title: "Sort the list" }),
    pr: create(PrRefSchema, { number: 34, url: "https://example.com/pull/34" }),
    after: create(TaskRefSchema, { id: "FT-1", title: "Load the list" }),
    handoff: create(ArtifactSchema, { kind: ArtifactKind.HANDOFF, name: "FT-2", title: "Handoff" }),
    actions: kinds.map((k) => action(k, k === CardActionKind.SETTLE ? "/f10:resolve FT-2" : "")),
  });

const merge = (o: { state?: string; choices?: string[] } = {}) =>
  create(FinishPreviewSchema, {
    does: "merge",
    pr: "https://example.com/pull/34",
    prNumber: 34,
    head: "h3adh3adh3ad",
    choices: o.choices ?? [],
    checks: create(HeadChecksSchema, {
      state: o.state ?? "green",
      sha: "h3adh3adh3ad",
      failed: o.state === "red" ? [create(CheckSchema, { name: "lint", url: "https://ci/lint" })] : [],
    }),
  });

const button = (root: Element, label: string) =>
  [...root.querySelectorAll("button")].find((b) => b.textContent === label) as HTMLButtonElement | undefined;

// every action reads the runs again once it is through
beforeEach(() => {
  vi.spyOn(api.runs, "getRunStatus").mockResolvedValue(create(GetRunStatusResponseSchema, {}));
});

afterEach(() => {
  vi.restoreAllMocks();
  document.body.innerHTML = "";
  forgetToken();
  openAsks.value = null;
});

describe("the card's actions", () => {
  it("offers only what the caller's token may call", () => {
    const all = card(CardActionKind.FINISH, CardActionKind.START, CardActionKind.RESUME, CardActionKind.SETTLE);
    const kinds = (procedures: string[]) =>
      offered(all, create(CallerSchema, { procedures })).map((a) => a.kind);

    expect(kinds([])).toEqual([]);
    expect(kinds([procs.start, procs.resume])).toEqual([CardActionKind.START, CardActionKind.RESUME]);
    expect(kinds([procs.finish, procs.forward])).toEqual([CardActionKind.FINISH, CardActionKind.SETTLE]);
    expect(offered(all, create(CallerSchema, { local: true })).length).toBe(4);
    expect(offered(all, null)).toEqual([]);

    caller.value = create(CallerSchema, { procedures: [] });
    expect(mount(<Actions card={all} project={P} />).textContent).toBe("");
  });

  it("links to the pull request in place of Finish where only a person merges", () => {
    caller.value = create(CallerSchema, { procedures: [] });
    const root = mount(<Actions card={card(CardActionKind.OPEN_PR)} project={P} />);
    expect(root.querySelector('a[href="https://example.com/pull/34"]')).not.toBeNull();
    expect(root.textContent).toContain("Only a person merges");
    expect(button(root, "Finish")).toBeUndefined();
  });

  it("shows what a finish will do, then sends it with the head that was shown", async () => {
    caller.value = create(CallerSchema, { local: true });
    const finish = vi
      .spyOn(api.runs, "finish")
      .mockResolvedValueOnce(create(FinishResponseSchema, { preview: merge() }))
      .mockResolvedValueOnce(create(FinishResponseSchema, { task: "FT-2", commit: "m3rgem3rge" }));

    const root = mount(<Actions card={card(CardActionKind.FINISH)} project={P} />);
    button(root, "Finish")!.click();
    await tick();

    expect(finish).toHaveBeenNthCalledWith(1, { project: P, task: "FT-2", preview: true });
    expect(root.textContent).toContain("Merges the pull request");
    expect(root.textContent).toContain("at h3adh3a");
    expect(root.textContent).toContain("checks green");
    expect(root.textContent).toContain("Must land first");
    expect(root.textContent).toContain("Load the list");
    expect(root.querySelector('a[href*="k=handoff"]')).not.toBeNull();

    button(root, "Confirm and merge")!.click();
    await tick();

    expect(finish).toHaveBeenNthCalledWith(2, { project: P, task: "FT-2", confirmHead: "h3adh3adh3ad" });
    expect(root.textContent).toContain("Finished. Merged as m3rgem3.");
  });

  it("offers no confirmation on red or running checks, or on a question it cannot answer", async () => {
    expect(whyNot(merge())).toBe("");
    expect(whyNot(merge({ state: "red" }))).toContain("checks failed");
    expect(whyNot(merge({ state: "pending" }))).toContain("still running");
    expect(whyNot(merge({ choices: ["FT-2 is the last open subtask of FT-9"] }))).toContain("terminal");
    expect(whyNot(create(FinishPreviewSchema, { does: "cleanup" }))).toBe("");

    caller.value = create(CallerSchema, { local: true });
    vi.spyOn(api.runs, "finish").mockResolvedValueOnce(
      create(FinishResponseSchema, { preview: merge({ state: "red" }) }),
    );
    const root = mount(<Actions card={card(CardActionKind.FINISH)} project={P} />);
    button(root, "Finish")!.click();
    await tick();

    expect(root.querySelector('a[href="https://ci/lint"]')).not.toBeNull();
    expect(button(root, "Confirm and merge")).toBeUndefined();
    expect(button(root, "Cancel")).toBeDefined();
  });

  it("draws a refusal's reason and its fix", async () => {
    const refused = new ConnectError(
      "f10: only a person merges in this project\nfix: merge the PR on the forge",
      Code.FailedPrecondition,
    );
    expect(refusal(refused)).toEqual({
      reason: "f10: only a person merges in this project",
      fix: "merge the PR on the forge",
    });
    expect(refusal(new Error("the daemon is stopping")).fix).toBe("");

    caller.value = create(CallerSchema, { local: true });
    vi.spyOn(api.runs, "finish").mockRejectedValueOnce(refused);
    const root = mount(<Actions card={card(CardActionKind.FINISH)} project={P} />);
    button(root, "Finish")!.click();
    await tick();

    expect(root.querySelector(".refused .error")!.textContent).toBe("f10: only a person merges in this project");
    expect(root.querySelector(".refused")!.textContent).toContain("Fix: merge the PR on the forge");
    expect(button(root, "Confirm and merge")).toBeUndefined();
  });

  it("starts, resumes and sends the findings to be settled, and shows each result", async () => {
    caller.value = create(CallerSchema, { local: true });
    const start = vi.spyOn(api.runs, "start").mockResolvedValue(create(StartResponseSchema, { batch: 7 }));
    const resume = vi.spyOn(api.runs, "resume").mockResolvedValue(create(ResumeResponseSchema, { batch: 7 }));
    const forward = vi.spyOn(api.runs, "forward").mockResolvedValue(create(ForwardResponseSchema, {}));

    const root = mount(
      <Actions card={card(CardActionKind.START, CardActionKind.RESUME, CardActionKind.SETTLE)} project={P} />,
    );
    // the card shows the last action's result
    button(root, "Start")!.click();
    await tick();
    expect(start).toHaveBeenCalledWith({ project: P, token: "FT-2", mode: StartMode.SHIP });
    expect(root.textContent).toContain("Batch 7 runs FT-2");

    button(root, "Resume")!.click();
    await tick();
    expect(resume).toHaveBeenCalledWith({ project: P, task: "FT-2" });
    expect(root.textContent).toContain("Batch 7 resumed.");

    button(root, "Settle the open findings")!.click();
    await tick();
    expect(forward).toHaveBeenCalledWith({ project: P, task: "FT-2", text: "/f10:resolve FT-2" });
    expect(root.textContent).toContain("Sent to the agent.");
  });

  it("keeps a result on the card after the card no longer offers the action", async () => {
    caller.value = create(CallerSchema, { local: true });
    vi.spyOn(api.runs, "start").mockResolvedValue(create(StartResponseSchema, { batch: 7 }));
    const done = vi.fn();

    const root = document.createElement("div");
    document.body.append(root);
    render(<Actions card={card(CardActionKind.START)} project={P} done={done} />, root);
    button(root, "Start")!.click();
    await tick();
    expect(done).toHaveBeenCalledTimes(1);

    // the card read again: the task runs now, so it offers nothing
    render(<Actions card={card()} project={P} done={done} />, root);
    await tick();
    expect(button(root, "Start")).toBeUndefined();
    expect(root.textContent).toContain("Batch 7 runs FT-2");

    // another task's card shows none of it
    const other = create(TaskCardSchema, { task: create(TaskRefSchema, { id: "FT-3" }) });
    render(<Actions card={other} project={P} done={done} />, root);
    await tick();
    expect(root.textContent).toBe("");
  });

  it("answers the task's own ask on the card", () => {
    const mine = create(AskSchema, {
      id: "k1",
      labels: { task: "ft-2" },
      questions: [create(QuestionSchema, { n: 1, text: "Reuse the plan?", options: ["reuse", "re-plan"] })],
    });
    const other = create(AskSchema, { id: "k2", labels: { task: "FT-3" } });
    expect(taskAsks([mine, other], "FT-2")).toEqual([mine]);
    expect(taskAsks(null, "FT-2")).toEqual([]);

    openAsks.value = [mine, other];
    caller.value = create(CallerSchema, { procedures: [procs.listAsks, procs.answerAsk] });
    const root = mount(<Actions card={card(CardActionKind.ANSWER)} project={P} />);
    expect(root.querySelectorAll("form.f-ask").length).toBe(1);
    expect(root.textContent).toContain("Reuse the plan?");
    expect(button(root, "Send answer")).toBeDefined();
  });
});
