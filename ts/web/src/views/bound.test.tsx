import { create } from "@bufbuild/protobuf";
import { render } from "preact";
import { afterEach, describe, expect, it, vi } from "vitest";

import { AskSchema } from "../../../gen/agents/v1/asks_pb";
import { EventSchema } from "../../../gen/f10/v1/events_pb";
import { KnownProjectSchema } from "../../../gen/f10/v1/projects_pb";
import { notifyAsk } from "../notify";
import { bind, bound, inBound, onEvent } from "../store";
import { Board } from "./Board";
import { ProjectPicker } from "./common";
import { boundAsks } from "./Inbox";
import { ServersView } from "./Servers";

vi.mock("../notify", async (orig) => ({ ...(await orig<typeof import("../notify")>()), notifyAsk: vi.fn(async () => {}) }));

const P = "/code/widgets";

function mount(node: preact.ComponentChild): HTMLElement {
  const root = document.createElement("div");
  document.body.append(root);
  render(node, root);
  return root;
}

const picker = () => (
  <ProjectPicker projects={[create(KnownProjectSchema, { id: "github.com/acme/gadgets", name: "gadgets" })]} value={P} onChange={() => {}} />
);

const ask = (id: string, labels: Record<string, string>) => create(AskSchema, { id, labels });

afterEach(() => {
  document.body.innerHTML = "";
  bind("");
});

describe("a tab opened for one project", () => {
  it("offers no other project, and a tab bound to none still does", () => {
    expect(mount(picker()).querySelector("input")).not.toBeNull();

    bind(P);
    expect(bound.value).toBe(P);
    expect(mount(picker()).textContent).toBe("");
    // the binding is the tab's own, apart from the project last opened
    expect(sessionStorage.getItem("f10.bound")).toBe(P);
    expect(localStorage.getItem("f10.bound")).toBeNull();
  });

  it("draws no empty card where the picker would be", () => {
    const empty = (root: HTMLElement) => [...root.querySelectorAll(".card")].filter((c) => !c.textContent && !c.children.length);

    expect(mount(<ServersView project={P} />).querySelector(".card input")).not.toBeNull();
    bind(P);
    for (const page of [<ServersView project={P} />, <Board project={P} />]) expect(empty(mount(page))).toEqual([]);
  });

  it("lists its own project's asks alone, from the main checkout or a worktree of it", () => {
    const asks = [
      ask("a", { main: P, task: "FT-1" }),
      ask("b", { worktree: "/code/widgets.FT-2-slug", task: "FT-2" }),
      ask("c", { main: "/code/gadgets", task: "GA-1" }),
    ];

    expect(boundAsks(asks)!.map((a) => a.id)).toEqual(["a", "b", "c"]);
    expect(boundAsks(null)).toBeNull();

    bind(P);
    expect(boundAsks(asks)!.map((a) => a.id)).toEqual(["a", "b"]);
    expect(inBound("/code/gadgets")).toBe(false);
  });

  it("is not notified of another project's ask", () => {
    const raised = (id: string, main: string) =>
      create(EventSchema, { kind: "ask_raised", payload: { case: "askRaised", value: { ask: ask(id, { main, task: "FT-1" }) } } });

    bind(P);
    onEvent(raised("a", "/code/gadgets"));
    expect(notifyAsk).not.toHaveBeenCalled();

    onEvent(raised("b", P));
    expect(vi.mocked(notifyAsk).mock.calls.map((c) => c[0].id)).toEqual(["b"]);
  });
});
