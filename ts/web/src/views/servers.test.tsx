import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { timestampNow } from "@bufbuild/protobuf/wkt";
import { render } from "preact";
import { afterEach, describe, expect, it, vi } from "vitest";

import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import { EventSchema } from "../../../gen/f10/v1/events_pb";
import {
  ListServicesResponseSchema,
  OutsideServerSchema,
  ServiceDeclSchema,
  ServiceRunSchema,
  ServiceState,
  WatchServiceLogsResponseSchema,
} from "../../../gen/f10/v1/services_pb";
import { TaskRefSchema } from "../../../gen/f10/v1/tasks_pb";
import { P as procs } from "../api";
import { BottomNav } from "../app";
import { addressOf, appendLog, groupRuns, stateWord } from "../servers";
import { caller } from "../session";
import { api, hasServers, onEvent, refreshServers, servers } from "../store";
import { CardServices, LOG_RETRY_MS, ServerChips, ServersBody, ServersView } from "./Servers";

const P = "github.com/acme/widgets";

const roots: Element[] = [];

function mount(node: preact.ComponentChild) {
  const root = document.createElement("div");
  document.body.append(root);
  render(node, root);
  roots.push(root);
  return root;
}

const tick = async (turns = 3) => {
  // a read, its signal and the redraw are a few turns of the loop apart
  for (let i = 0; i < turns; i++) await new Promise((r) => setTimeout(r));
};
const ref = (id: string, title = "") => create(TaskRefSchema, { id, title });

const run = (service: string, task: string, state: ServiceState, o: MessageInitShape<typeof ServiceRunSchema> = {}) =>
  create(ServiceRunSchema, {
    service,
    task: task ? ref(task, `${task} title`) : undefined,
    state,
    declared: true,
    ...o,
  });

const listed = (o: MessageInitShape<typeof ListServicesResponseSchema> = {}) =>
  create(ListServicesResponseSchema, {
    declared: [
      create(ServiceDeclSchema, { name: "web", port: "task" }),
      create(ServiceDeclSchema, { name: "worker", shared: true }),
    ],
    runs: [
      run("web", "FT-9", ServiceState.READY, {
        port: 3009,
        url: "http://localhost:3009",
        run: "r1",
        startedBy: "agent",
        startedAt: timestampNow(),
      }),
      run("api", "FT-9", ServiceState.NOT_STARTED, { port: 4009, url: "http://localhost:4009" }),
      run("web", "FT-12", ServiceState.EXITED, { port: 3012, run: "r2", exitCode: 7, startedBy: "person" }),
    ],
    shared: [run("worker", "", ServiceState.READY, { run: "r3", startedBy: "dashboard" })],
    outside: [
      create(OutsideServerSchema, {
        task: ref("FT-30", "Another task"),
        port: 5173,
        url: "http://localhost:5173",
        pid: 4242,
        command: "node",
        dir: "/code/widgets.FT-30",
      }),
    ],
    ...o,
  });

const button = (root: Element, text: string, at = 0) =>
  [...root.querySelectorAll("button")].filter((b) => b.textContent === text)[at] as HTMLButtonElement;

const local = () => create(CallerSchema, { local: true });

afterEach(() => {
  for (const r of roots.splice(0)) render(null, r);
  document.body.innerHTML = "";
  vi.restoreAllMocks();
  vi.useRealTimers();
  caller.value = null;
  servers.value = null;
});

describe("the servers' rules", () => {
  it("groups the runs by task, a task where its first run is", () => {
    const groups = groupRuns(listed().runs);
    expect(groups.map((g) => [g.task?.id, g.rows.map((r) => r.service)])).toEqual([
      ["FT-9", ["web", "api"]],
      ["FT-12", ["web"]],
    ]);
  });

  it("words an exit with its code", () => {
    expect(listed().runs.map(stateWord)).toEqual(["ready", "not started", "exited (7)"]);
  });

  it("gives another device the address by the host the page came from", () => {
    expect(addressOf("http://localhost:3009", "localhost")).toBe("http://localhost:3009");
    expect(addressOf("http://localhost:3009", "127.0.0.1")).toBe("http://localhost:3009");
    expect(addressOf("http://localhost:3009", "mac.tail1234.ts.net")).toBe("http://mac.tail1234.ts.net:3009");
    expect(addressOf("", "mac.tail1234.ts.net")).toBe("");
  });

  it("keeps the newest end of a log, cut at a line", () => {
    expect(appendLog("one\n", "two\n", 100)).toBe("one\ntwo\n");
    expect(appendLog("one\ntwo\n", "three\nfour\n", 12)).toBe("three\nfour\n");
  });
});

describe("the Servers page", () => {
  it("draws each task's services, the shared ones and the servers started outside", () => {
    caller.value = local();
    const root = mount(<ServersBody res={listed()} project={P} changed={() => {}} picked={null} pick={() => {}} />);

    expect([...root.querySelectorAll("[data-group]")].map((g) => g.getAttribute("data-group"))).toEqual([
      "FT-9",
      "FT-12",
      "shared",
      "outside",
    ]);

    const web = root.querySelector('[data-group="FT-9"] [data-service="web"]')!;
    expect(web.textContent).toContain("ready");
    expect(web.textContent).toContain("by agent");
    expect(web.querySelector("a")?.getAttribute("href")).toBe("http://localhost:3009");
    expect([...web.querySelectorAll("button")].map((b) => b.textContent)).toEqual(["Stop", "Restart", "Log"]);

    // one not started offers a start and its port, and no link to an address nothing answers on
    const api9 = root.querySelector('[data-group="FT-9"] [data-service="api"]')!;
    expect([...api9.querySelectorAll("button")].map((b) => b.textContent)).toEqual(["Start"]);
    expect(api9.textContent).toContain("port 4009");
    expect(api9.querySelector("a")).toBeNull();

    expect(root.querySelector('[data-group="FT-12"] [data-service="web"]')?.textContent).toContain("exited (7)");

    const outside = root.querySelector("[data-outside]")!;
    expect(outside.textContent).toContain("started outside f10");
    expect(outside.textContent).toContain("pid 4242 in /code/widgets.FT-30");
    expect(outside.textContent).toContain("No log");
    expect(outside.querySelectorAll("button")).toHaveLength(0);
    expect(outside.querySelector('a[target="_blank"]')?.getAttribute("href")).toBe("http://localhost:5173");
  });

  it("calls each action with the service and its task, then reads again", async () => {
    caller.value = local();
    const stop = vi.spyOn(api.services, "stopService").mockResolvedValue({} as never);
    const restart = vi.spyOn(api.services, "restartService").mockResolvedValue({} as never);
    const start = vi.spyOn(api.services, "startService").mockResolvedValue({} as never);
    const changed = vi.fn();
    const root = mount(<ServersBody res={listed()} project={P} changed={changed} picked={null} pick={() => {}} />);

    button(root, "Stop").click();
    await tick();
    expect(stop).toHaveBeenCalledWith({ project: P, task: "FT-9", services: ["web"] });

    button(root, "Restart").click();
    await tick();
    expect(restart).toHaveBeenCalledWith({ project: P, task: "FT-9", services: ["web"] });

    button(root, "Start").click();
    await tick();
    expect(start).toHaveBeenCalledWith({ project: P, task: "FT-9", services: ["api"] });

    // a shared service is named with no task
    button(root, "Stop", 1).click();
    await tick();
    expect(stop).toHaveBeenLastCalledWith({ project: P, task: "", services: ["worker"] });
    expect(changed).toHaveBeenCalledTimes(4);
  });

  it("shows a refused action's reason on its row", async () => {
    caller.value = local();
    vi.spyOn(api.services, "startService").mockRejectedValue(new Error("api: port 4009 is taken by node (pid 7)"));
    const root = mount(<ServersBody res={listed()} project={P} changed={() => {}} picked={null} pick={() => {}} />);

    button(root, "Start").click();
    await tick();
    expect(root.querySelector('[data-service="api"] .error')?.textContent).toContain("port 4009 is taken by node (pid 7)");
  });

  it("hides what a token cannot call", () => {
    caller.value = create(CallerSchema, { procedures: [procs.listServices] });
    const root = mount(<ServersBody res={listed()} project={P} changed={() => {}} picked={null} pick={() => {}} />);
    expect(root.querySelectorAll("button")).toHaveLength(0);
    // the state and the address are still there to read
    expect(root.querySelector('[data-service="web"]')?.textContent).toContain("ready");
  });

  it("follows a picked service's log and starts again for another", async () => {
    caller.value = local();
    vi.spyOn(api.services, "listServices").mockResolvedValue(listed());
    const asked: unknown[] = [];
    vi.spyOn(api.services, "watchServiceLogs").mockImplementation((req, opts) => {
      asked.push(req);
      const service = (req as { service: string }).service;
      return (async function* () {
        yield create(WatchServiceLogsResponseSchema, { text: `${service} line 1\n` });
        yield create(WatchServiceLogsResponseSchema, { text: `${service} line 2\n` });
        // a followed log stays open until the page lets go of it
        await new Promise((r) => opts?.signal?.addEventListener("abort", r));
      })() as never;
    });

    const root = mount(<ServersView project={P} />);
    await tick();
    expect(root.querySelector("[data-log]")).toBeNull();

    button(root, "Log").click();
    await tick();
    await tick();
    expect(asked[0]).toEqual({ project: P, task: "FT-9", service: "web", tail: 500, follow: true, run: "", offset: 0n });
    expect(root.querySelector('[data-log="web"] pre')?.textContent).toBe("web line 1\nweb line 2\n");
    expect(button(root, "Log shown").getAttribute("aria-pressed")).toBe("true");

    // the shared worker's log replaces it
    button(root, "Log", 1).click();
    await tick();
    await tick();
    expect(asked[1]).toEqual({ project: P, task: "", service: "worker", tail: 500, follow: true, run: "", offset: 0n });
    expect(root.querySelector('[data-log="worker"] pre')?.textContent).toBe("worker line 1\nworker line 2\n");
    expect(root.querySelector('[data-log="web"]')).toBeNull();
  });

  it("asks for the log again from where it stood when the stream breaks, and not after a refusal", async () => {
    caller.value = local();
    vi.spyOn(api.services, "listServices").mockResolvedValue(listed());
    const asked: { run?: string; offset?: bigint; tail?: number }[] = [];
    const refuse = { now: false };
    vi.spyOn(api.services, "watchServiceLogs").mockImplementation((req, opts) => {
      asked.push(req as never);
      const first = asked.length === 1;
      return (async function* () {
        if (refuse.now) throw new ConnectError("service web was never started here", Code.NotFound);
        if (first) {
          yield create(WatchServiceLogsResponseSchema, { text: "before\n", run: "r1", offset: 7n });
          // the daemon goes away mid-stream
          throw new ConnectError("the daemon is restarting", Code.Unavailable);
        }
        yield create(WatchServiceLogsResponseSchema, { text: "after\n", run: "r1", offset: 13n });
        await new Promise((r) => opts?.signal?.addEventListener("abort", r));
      })() as never;
    });

    const root = mount(<ServersView project={P} />);
    await tick();
    vi.useFakeTimers();
    button(root, "Log").click();
    await vi.advanceTimersByTimeAsync(50);
    expect(root.querySelector(".service-log .error")?.textContent).toContain("the daemon is restarting");

    await vi.advanceTimersByTimeAsync(LOG_RETRY_MS + 50);
    expect(asked).toHaveLength(2);
    expect(asked[1]).toMatchObject({ run: "r1", offset: 7n, tail: 0 });
    expect(root.querySelector('[data-log="web"] pre')?.textContent).toBe("before\nafter\n");
    // the error goes once the log flows again
    expect(root.querySelector(".service-log .error")).toBeNull();

    // a refusal is shown and not asked about again
    refuse.now = true;
    button(root, "Log", 1).click();
    await vi.advanceTimersByTimeAsync(LOG_RETRY_MS * 3);
    expect(asked).toHaveLength(3);
    expect(root.querySelector(".service-log .error")?.textContent).toContain("never started here");
  });

  it("reads again when a service changes, and keeps the list when a read fails", async () => {
    caller.value = local();
    const list = vi.spyOn(api.services, "listServices").mockResolvedValue(listed());
    const root = mount(<ServersView project={P} />);
    await tick();
    expect(list).toHaveBeenCalledTimes(1);
    expect(root.querySelectorAll("[data-service]").length).toBe(4);

    list.mockRejectedValue(new Error("the daemon is restarting"));
    await refreshServers(P);
    await tick();
    expect(root.querySelector(".error")?.textContent).toContain("the daemon is restarting");
    expect(root.querySelectorAll("[data-service]").length).toBe(4);
  });

  it("says so for a project that declares no service", async () => {
    caller.value = local();
    vi.spyOn(api.services, "listServices").mockResolvedValue(create(ListServicesResponseSchema, {}));
    const root = mount(<ServersView project={P} />);
    await tick();
    expect(root.textContent).toContain("This project declares no service");
    expect(root.querySelector("[data-group]")).toBeNull();
  });
});

describe("the Servers tab", () => {
  it("is shown only for a project with services", async () => {
    caller.value = local();
    const root = mount(<BottomNav />);
    const hrefs = () => [...root.querySelectorAll("a")].map((a) => a.getAttribute("href"));

    expect(hasServers()).toBe(false);
    expect(hrefs()).not.toContain("/servers");
    const before = hrefs();

    servers.value = { project: P, res: create(ListServicesResponseSchema, {}), error: "" };
    await tick();
    // a project that declares none has the tabs it had
    expect(hrefs()).toEqual(before);

    servers.value = { project: P, res: listed(), error: "" };
    await tick();
    expect(hasServers()).toBe(true);
    // the bar's five entries are taken, so it sits behind More
    expect(hrefs()).not.toContain("/servers");
    root.querySelector("button")!.click();
    await tick();
    expect(hrefs()).toContain("/servers");
  });

  it("is hidden from a token that cannot list services", () => {
    caller.value = create(CallerSchema, { procedures: [procs.board, procs.day, procs.listAsks] });
    servers.value = { project: P, res: listed(), error: "" };
    const root = mount(<BottomNav />);
    expect([...root.querySelectorAll("a")].map((a) => a.getAttribute("href"))).not.toContain("/servers");
  });
});

describe("a task's servers on its cards", () => {
  it("draws the card's services with their actions, and nothing for a task with none", () => {
    caller.value = local();
    const res = listed();
    const root = mount(
      <CardServices runs={res.runs.slice(0, 2)} outside={res.outside} project={P} changed={() => {}} />,
    );
    expect(root.querySelector("h2")?.textContent).toBe("Servers");
    expect([...root.querySelectorAll("[data-service]")].map((r) => r.getAttribute("data-service"))).toEqual(["web", "api"]);
    expect(root.querySelector("[data-outside]")).not.toBeNull();
    // the logs are on the Servers page, which the section links to
    expect(root.querySelector(".section-head a")?.getAttribute("href")).toContain("/servers");
    expect(button(root, "Log")).toBeUndefined();

    const none = mount(<CardServices runs={[]} outside={[]} project={P} changed={() => {}} />);
    expect(none.innerHTML).toBe("");
  });

  it("shows a chip for each server of the task that is up", () => {
    servers.value = { project: P, res: listed(), error: "" };

    const up = mount(<ServerChips task="ft-9" />);
    expect(up.querySelectorAll(".tag")).toHaveLength(1);
    expect(up.textContent).toContain("web");
    expect(up.querySelector("a")?.getAttribute("href")).toBe("http://localhost:3009");

    // an exited one is no chip, and a server started outside is
    expect(mount(<ServerChips task="FT-12" />).innerHTML).toBe("");
    expect(mount(<ServerChips task="FT-30" />).textContent).toContain("outside f10");
  });

  it("reads the services again on a service_changed event", async () => {
    vi.useFakeTimers();
    caller.value = local();
    const list = vi.spyOn(api.services, "listServices").mockResolvedValue(listed());
    // every event also reads the runs again, which is not this test's subject
    vi.spyOn(api.runs, "getRunStatus").mockResolvedValue({ runs: [] } as never);
    // the store reads the project last opened, which a visit sets
    const { setProject } = await import("../store");
    setProject(P);
    list.mockClear();

    onEvent(create(EventSchema, { kind: "service_changed" }));
    await vi.advanceTimersByTimeAsync(1100);
    expect(list).toHaveBeenCalledWith({ project: P });
  });
});
