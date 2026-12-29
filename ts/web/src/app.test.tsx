import { create } from "@bufbuild/protobuf";
import { render } from "preact";
import { afterEach, describe, expect, it } from "vitest";

import { CallerSchema } from "../../gen/f10/v1/daemon_pb";
import { P } from "./api";
import { barOf, BottomNav, type Tab } from "./app";
import { route } from "./router";
import { caller } from "./session";
import { openAsks } from "./store";

const tab = (path: string): Tab => ({ path, label: path, show: true });
const nine = ["/me", "/project", "/day", "/runs", "/agents", "/inbox", "/board", "/start", "/capture"];
const paths = (tabs: Tab[]) => tabs.map((t) => t.path);
const tick = () => new Promise((r) => setTimeout(r));

function mount(node: preact.ComponentChild) {
  const root = document.createElement("div");
  document.body.append(root);
  render(node, root);
  return root;
}

afterEach(() => {
  document.body.innerHTML = "";
  caller.value = null;
  openAsks.value = null;
  route.value = { path: "/", q: new URLSearchParams() };
});

describe("the phone's bar", () => {
  it("keeps four pages and puts the rest behind More", () => {
    const { bar, more } = barOf(nine.map(tab));
    expect(paths(bar)).toEqual(["/me", "/day", "/runs", "/inbox"]);
    expect(paths(more)).toEqual(["/project", "/agents", "/board", "/start", "/capture"]);
  });

  it("shows every page when five or fewer are allowed", () => {
    const five = nine.slice(0, 5).map(tab);
    expect(barOf(five)).toEqual({ bar: five, more: [] });
  });

  it("gives a missing page's place to the next one", () => {
    const { bar, more } = barOf(nine.filter((p) => p !== "/me").map(tab));
    expect(paths(bar)).toEqual(["/day", "/runs", "/inbox", "/project"]);
    expect(paths(more)).toEqual(["/agents", "/board", "/start", "/capture"]);
  });

  it("shows the inbox badge with More closed, and reaches every page", async () => {
    caller.value = create(CallerSchema, { local: true });
    openAsks.value = Array.from({ length: 12 }) as never;
    route.value = { path: "/board", q: new URLSearchParams() };
    const root = mount(<BottomNav />);

    expect(root.querySelector(".more")).toBeNull();
    expect(root.querySelector('a[href="/inbox"] .badge')?.textContent).toBe("12");
    const more = root.querySelector("button")!;
    // the open page is one More holds, so More is the tab marked
    expect(more.className).toBe("on");
    expect(more.getAttribute("aria-expanded")).toBe("false");

    more.click();
    await tick();
    const links = [...root.querySelectorAll("a")].map((a) => a.getAttribute("href"));
    expect(links.sort()).toEqual([...nine].sort());
    expect(more.getAttribute("aria-expanded")).toBe("true");

    route.value = { path: "/start", q: new URLSearchParams() };
    await tick();
    expect(root.querySelector(".more")).toBeNull();

    // coming back to the page it was opened on does not open it again
    route.value = { path: "/board", q: new URLSearchParams() };
    await tick();
    expect(root.querySelector(".more")).toBeNull();
  });

  it("keeps the inbox and its badge in the bar without My day", () => {
    caller.value = create(CallerSchema, {
      procedures: [P.board, P.day, P.status, P.listAgents, P.listWorkspaces, P.listAsks, P.start, P.createTask],
    });
    openAsks.value = Array.from({ length: 3 }) as never;
    const root = mount(<BottomNav />);
    // eight pages: Inbox ranks in the first four whatever else is allowed
    expect(root.querySelector('a[href="/inbox"] .badge')?.textContent).toBe("3");
    expect(root.querySelector("button")?.textContent).toBe("More");
  });
});
