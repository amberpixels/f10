import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { timestampFromMs, timestampNow } from "@bufbuild/protobuf/wkt";
import { render } from "preact";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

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
import { route, rename } from "../router";
import { countOf } from "../shell/counts";
import { full } from "../shell/full";
import { rows } from "../shell/pages";
import { serversUp } from "../now/lines";
import { addressOf, appendLog, countLine, groupRuns, logHref, newest, pickedIn, stateTag, whoWhen } from "../servers";
import { LOG_RETRY_MS } from "../services/ServerLog";
import { caller } from "../session";
import { api, hasServers, onEvent, refreshServers, servers, setProject } from "../store";
import { known, knowing } from "../testing";
import { CardServices, ServersBody, ServersView } from "./Servers";

const P = "/code/widgets";

beforeEach(() => knowing(known("widgets"), known("gadgets")));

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
  rename("/apps");
});

describe("the servers' rules", () => {
  it("groups the runs by task, a task where its first run is", () => {
    const groups = groupRuns(listed().runs);
    expect(groups.map((g) => [g.task?.id, g.rows.map((r) => r.service)])).toEqual([
      ["FT-9", ["web", "api"]],
      ["FT-12", ["web"]],
    ]);
  });

  it("words each state, with a colour only where it says how it went", () => {
    const tag = (state: ServiceState, exitCode = 0) => {
      const t = stateTag(run("web", "FT-9", state, { exitCode }));
      return [t.word, t.tone, t.icon];
    };
    expect(tag(ServiceState.NOT_STARTED)).toEqual(["Not started", undefined, "idle"]);
    expect(tag(ServiceState.STARTING)).toEqual(["Starting", "agent", "run"]);
    expect(tag(ServiceState.READY)).toEqual(["Ready", "ok", "check"]);
    expect(tag(ServiceState.STOPPED)).toEqual(["Stopped", undefined, "stop"]);
    expect(tag(ServiceState.GONE)).toEqual(["Gone", undefined, "warn"]);
    expect(tag(ServiceState.EXITED, 1)).toEqual(["Exited with 1", "bad", "cross"]);
    expect(tag(ServiceState.EXITED, 127)).toEqual(["Exited with 127", "bad", "cross"]);
    // it ended without failing
    expect(tag(ServiceState.EXITED, 0)).toEqual(["Exited with 0", undefined, "stop"]);
    expect(tag(ServiceState.UNSPECIFIED)[0]).toBe("Unknown");
  });

  it("says who started a server and when, and never who ended it", () => {
    const now = Date.now();
    const at = (min: number) => timestampFromMs(now - min * 60_000);
    const say = (state: ServiceState, o: MessageInitShape<typeof ServiceRunSchema> = {}) =>
      whoWhen(run("web", "FT-9", state, { run: "r1", startedBy: "agent", startedAt: at(120), stateAt: at(4), ...o }), now);
    expect(say(ServiceState.READY)).toBe("By an agent, 2 h ago");
    expect(say(ServiceState.STARTING, { startedBy: "person" })).toBe("By you, 2 h ago");
    expect(say(ServiceState.READY, { startedBy: "dashboard" })).toBe("From f10 web, 2 h ago");
    expect(say(ServiceState.READY, { startedBy: "cron" })).toBe("By cron, 2 h ago");
    expect(say(ServiceState.READY, { startedBy: "" })).toBe("Started 2 h ago");
    expect(say(ServiceState.READY, { startedAt: undefined })).toBe("By an agent");
    expect(say(ServiceState.EXITED)).toBe("Started by an agent 2 h ago, ended 4 min ago");
    expect(say(ServiceState.STOPPED, { startedBy: "dashboard" })).toBe("Started from f10 web 2 h ago, ended 4 min ago");
    expect(say(ServiceState.STOPPED, { startedBy: "" })).toBe("Started 2 h ago, ended 4 min ago");
    expect(say(ServiceState.EXITED, { stateAt: undefined })).toBe("Started by an agent 2 h ago");
    // its state's time is when it was last seen, not when it went
    expect(say(ServiceState.GONE)).toBe("Started by an agent 2 h ago");
    expect(whoWhen(run("web", "FT-9", ServiceState.NOT_STARTED), now)).toBe("");
  });

  it("counts what is up as the row does, and what failed and what is outside apart", () => {
    setProject(P);
    const line = (o: MessageInitShape<typeof ListServicesResponseSchema>) => {
      const res = listed(o);
      servers.value = { project: P, res, error: "" };
      const text = countLine(res);
      if (text) expect(Number(/^\d+/.exec(text)?.[0] ?? 0)).toBe(countOf("apps")?.n);
      return text;
    };
    expect(line({})).toBe("2 are up, 1 stopped with an error. 1 was started outside f10.");
    expect(line({ shared: [], outside: [] })).toBe("1 is up, 1 stopped with an error.");
    expect(line({ runs: [run("web", "FT-9", ServiceState.GONE, { run: "r" })], shared: [], outside: [] })).toBe("None is up.");
    expect(line({ runs: [], shared: [], outside: [...listed().outside, ...listed().outside] })).toBe("None is up. 2 were started outside f10.");
    expect(line({ runs: [], shared: [], outside: [] })).toBe("");
  });

  it("names a log in the address, a shared server's with no task", () => {
    const back = (to: string) => pickedIn(new URL(to, "http://x").searchParams);
    expect(back(logHref(P, { task: "FT-9", service: "web" }))).toEqual({ task: "FT-9", service: "web" });
    expect(back(logHref(P, { task: "", service: "worker" }))).toEqual({ task: "", service: "worker" });
    expect(back(logHref(P, null))).toBeNull();
  });

  it("draws an action's answer until the list has caught up", () => {
    const at = (s: number) => timestampFromMs(1_000_000 + s * 1000);
    const r = (id: string, state: ServiceState, s: number) => run("web", "FT-9", state, { run: id, stateAt: at(s) });
    const none = run("web", "FT-9", ServiceState.NOT_STARTED);
    const started = r("r2", ServiceState.STARTING, 5);
    expect(newest(none, null, "")).toBe(none);
    // the old list still has no run, or the run before
    expect(newest(none, started, "")).toEqual(started);
    expect(newest(r("r1", ServiceState.READY, 1), started, "r1")).toEqual(started);
    const ready = r("r2", ServiceState.READY, 7);
    expect(newest(ready, started, "r1")).toBe(ready);
    // stopped: the same run, first as it was and then as it is
    const stopped = r("r1", ServiceState.STOPPED, 9);
    expect(newest(r("r1", ServiceState.READY, 1), stopped, "r1")).toEqual(stopped);
    expect(newest({ ...r("r1", ServiceState.READY, 1), declared: false }, stopped, "r1").declared).toBe(false);
    const same = r("r1", ServiceState.STOPPED, 9);
    expect(newest(same, stopped, "r1")).toBe(same);
    // somebody started it again since
    const third = r("r3", ServiceState.READY, 12);
    expect(newest(third, stopped, "r1")).toBe(third);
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

describe("the Apps page", () => {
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
    expect(web.textContent).toContain("Ready");
    expect(web.textContent).toContain("By an agent, just now");
    expect(web.querySelector("a")?.getAttribute("href")).toBe("http://localhost:3009");
    expect([...web.querySelectorAll("button")].map((b) => b.textContent)).toEqual(["Restart", "Stop", "Log"]);

    // one not started offers a start and its port, and no link to an address nothing answers on
    const api9 = root.querySelector('[data-group="FT-9"] [data-service="api"]')!;
    expect([...api9.querySelectorAll("button")].map((b) => b.textContent)).toEqual(["Start"]);
    expect(api9.textContent).toContain("Port 4009");
    expect(api9.querySelector("a")).toBeNull();

    expect(root.querySelector('[data-group="FT-12"] [data-service="web"]')?.textContent).toContain("Exited with 7");

    const outside = root.querySelector("[data-outside]")!;
    expect(outside.textContent).toContain("Started outside f10");
    expect(outside.textContent).toContain("pid 4242 in /code/widgets.FT-30");
    expect(outside.textContent).toContain("It has no log here");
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
    expect(root.querySelector('[data-service="api"] [role=alert]')?.textContent).toBe("api: port 4009 is taken by node (pid 7)");
  });

  it("hides what a token cannot call", () => {
    caller.value = create(CallerSchema, { procedures: [procs.listServices] });
    const root = mount(<ServersBody res={listed()} project={P} changed={() => {}} picked={null} pick={() => {}} />);
    expect(root.querySelectorAll("button")).toHaveLength(0);
    // the state and the address are still there to read
    expect(root.querySelector('[data-service="web"]')?.textContent).toContain("Ready");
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
    expect(button(root, "Log").getAttribute("aria-pressed")).toBe("true");
    expect(root.querySelector(".f-serverlog h2")?.textContent).toBe("Log of web, FT-9");

    // the shared worker's log replaces it
    button(root, "Log", 2).click();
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
        if (refuse.now) throw new ConnectError("worker was never started here", Code.NotFound);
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
    expect(root.querySelector(".f-serverlog [role=alert]")?.textContent).toContain("The daemon is restarting");

    await vi.advanceTimersByTimeAsync(LOG_RETRY_MS + 50);
    expect(asked).toHaveLength(2);
    expect(asked[1]).toMatchObject({ run: "r1", offset: 7n, tail: 0 });
    expect(root.querySelector('[data-log="web"] pre')?.textContent).toBe("before\nafter\n");
    // the error goes once the log flows again
    expect(root.querySelector(".f-serverlog [role=alert]")).toBeNull();

    // a refusal is shown and not asked about again
    refuse.now = true;
    button(root, "Log", 2).click();
    await vi.advanceTimersByTimeAsync(LOG_RETRY_MS * 3);
    expect(asked).toHaveLength(3);
    expect(root.querySelector(".f-serverlog [role=alert]")?.textContent).toBe("worker was never started here");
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
    expect(root.querySelector("[role=alert]")?.textContent).toContain("The apps were not read: the daemon is restarting");
    expect(root.querySelectorAll("[data-service]").length).toBe(4);
  });

  it("says so for a project that declares no service", async () => {
    caller.value = local();
    vi.spyOn(api.services, "listServices").mockResolvedValue(create(ListServicesResponseSchema, {}));
    const root = mount(<ServersView project={P} />);
    await tick();
    expect(root.textContent).toContain("This project declares no app");
    expect(root.querySelector("[data-group]")).toBeNull();
  });
});

/** phone sets whether the window is a phone's. */
const phone = (on: boolean) => vi.stubGlobal("matchMedia", (q: string) => ({ matches: on && q.includes("600px"), addEventListener() {}, removeEventListener() {} }));

/** logs answers every log with one line and stays open. */
const logs = () =>
  vi.spyOn(api.services, "watchServiceLogs").mockImplementation((req, opts) =>
    (async function* () {
      yield create(WatchServiceLogsResponseSchema, { text: `${(req as { service: string }).service} runs\n`, run: "r1", offset: 1n });
      await new Promise((r) => opts?.signal?.addEventListener("abort", r));
    })() as never,
  );

describe("a row after its key is pressed", () => {
  const at = (s: number) => timestampFromMs(1_000_000 + s * 1000);
  const ready = () => run("web", "FT-9", ServiceState.READY, { run: "r1", url: "http://localhost:3009", port: 3009, stateAt: at(1) });
  const row = (r: ReturnType<typeof run>) => mount(<CardServices runs={[r]} outside={[]} project={P} changed={() => undefined} />);
  const words = (root: Element) => [...root.querySelectorAll("button")].map((b) => b.textContent);

  it("says what it does, takes no second call, and draws the answer before the list is read", async () => {
    caller.value = local();
    let answer = (_: unknown) => {};
    const stop = vi.spyOn(api.services, "stopService").mockReturnValue(new Promise((r) => (answer = r)) as never);
    const restart = vi.spyOn(api.services, "restartService").mockResolvedValue({ runs: [] } as never);
    const root = row(ready());
    button(root, "Stop").click();
    await tick();
    expect(words(root)).toEqual(["Restart", "Stopping"]);
    button(root, "Stopping").click();
    button(root, "Restart").click();
    await tick();
    expect(stop).toHaveBeenCalledTimes(1);
    expect(restart).not.toHaveBeenCalled();

    // the card's changed says nothing of when it is read again
    answer({ runs: [run("web", "FT-9", ServiceState.STOPPED, { run: "r1", stateAt: at(9) })] });
    await tick();
    expect(words(root)).toEqual(["Start"]);
    expect(root.textContent).toContain("Stopped");
    expect(root.querySelector('a[target="_blank"]')).toBeNull();
  });

  it("keeps the answer over a read that fails", async () => {
    caller.value = local();
    const list = vi.spyOn(api.services, "listServices").mockResolvedValue(listed({ runs: [ready()], shared: [], outside: [] }));
    vi.spyOn(api.services, "stopService").mockImplementation((async () => {
      list.mockRejectedValue(new Error("the daemon is restarting"));
      return { runs: [run("web", "FT-9", ServiceState.STOPPED, { run: "r1", stateAt: at(9) })] };
    }) as never);
    const root = mount(<ServersView project={P} />);
    await tick();
    button(root, "Stop").click();
    await tick(5);
    expect(root.querySelector("[role=alert]")).not.toBeNull();
    expect(words(root)).toEqual(["Start", "Log"]);
  });

  it("keeps the focus in the row", async () => {
    caller.value = local();
    vi.spyOn(api.services, "stopService").mockImplementation(
      (async (q: { services: string[] }) => ({ runs: [run(q.services[0], "FT-9", ServiceState.STOPPED, { run: "r1", stateAt: at(9) })] })) as never,
    );
    vi.spyOn(api.services, "startService").mockImplementation(
      (async () => ({ runs: [run("web", "FT-9", ServiceState.STARTING, { run: "r2", stateAt: at(12) })] })) as never,
    );
    const pressed = async (b: HTMLElement) => {
      b.focus();
      b.click();
      await tick();
      return document.activeElement as HTMLElement;
    };
    const root = row(ready());
    const start = await pressed(button(root, "Stop"));
    expect(start.textContent).toBe("Start");
    expect((await pressed(start)).textContent).toBe("Restart");

    // nothing to start again: the log's key takes it, else the name
    const old = { ...ready(), declared: false } as ReturnType<typeof run>;
    servers.value = null;
    const page = mount(<ServersBody res={listed({ runs: [old] })} project={P} changed={() => {}} picked={null} pick={() => {}} />);
    expect((await pressed(button(page, "Stop"))).textContent).toBe("Log");
    caller.value = create(CallerSchema, { procedures: [procs.listServices, procs.stopService] });
    const bare = row(ready());
    expect((await pressed(button(bare, "Stop"))).getAttribute("data-key")).toBe("name");
  });

  it("offers a server no longer declared only what it can still do", () => {
    caller.value = local();
    const gone = (state: ServiceState) => run("web", "FT-9", state, { run: "r1", declared: false });
    const root = (state: ServiceState) =>
      mount(<ServersBody res={listed({ runs: [gone(state)], shared: [] })} project={P} changed={() => {}} picked={null} pick={() => {}} />);
    expect(words(root(ServiceState.READY))).toEqual(["Stop", "Log"]);
    const off = root(ServiceState.STOPPED);
    expect(words(off)).toEqual(["Log"]);
    expect(off.textContent).toContain("no longer declares this app");
  });
});

describe("the log's address", () => {
  const open = async () => {
    caller.value = local();
    vi.spyOn(api.services, "listServices").mockResolvedValue(listed());
    const root = mount(<ServersView project={P} />);
    await tick();
    return root;
  };
  const shown = (root: Element) => root.querySelector("[data-log]")?.getAttribute("data-log");

  afterEach(() => vi.unstubAllGlobals());

  it("is replaced on a wide screen, where the focus stays on the key", async () => {
    phone(false);
    logs();
    const root = await open();
    const n = history.length;
    const key = button(root, "Log");
    key.focus();
    key.click();
    await tick();
    expect(shown(root)).toBe("web");
    expect(pickedIn(route.value.q)).toEqual({ task: "FT-9", service: "web" });
    expect(document.activeElement).toBe(key);
    key.click();
    await tick();
    expect(shown(root)).toBeUndefined();
    expect(history.length).toBe(n);
  });

  it("is an entry of its own on a phone, where the log has the screen and the focus", async () => {
    phone(true);
    logs();
    const root = await open();
    const n = history.length;
    button(root, "Log").click();
    await tick();
    expect(history.length).toBe(n + 1);
    expect(full.value).toBe(true);
    expect(document.activeElement?.textContent).toBe("Log of web, FT-9");

    button(root, "All apps").click();
    await new Promise((r) => setTimeout(r, 60));
    expect(shown(root)).toBeUndefined();
    expect(full.value).toBe(false);
    expect(document.activeElement).toBe(button(root, "Log"));
  });

  it("opens a log by itself, also of a server the list lacks, and gives the bars back on leaving", async () => {
    phone(true);
    logs();
    rename(logHref(P, { task: "ft-9", service: "web" }));
    const root = await open();
    expect(shown(root)).toBe("web");
    expect(root.querySelector("[aria-pressed=true]")?.getAttribute("aria-label")).toBe("Log of web, FT-9");
    const n = history.length;
    button(root, "All apps").click();
    await tick();
    expect(shown(root)).toBeUndefined();
    expect(history.length).toBe(n);
    await new Promise((r) => setTimeout(r, 60));
    expect(full.value).toBe(false);

    rename(logHref(P, { task: "FT-77", service: "nope" }));
    await tick();
    expect(shown(root)).toBe("nope");
    expect(full.value).toBe(true);
    await new Promise((r) => setTimeout(r, 60));
    render(null, root);
    await tick();
    expect(full.value).toBe(false);
  });

  it("shows no log to a token that may not read one", async () => {
    const watch = logs();
    rename(logHref(P, { task: "FT-9", service: "web" }));
    vi.spyOn(api.services, "listServices").mockResolvedValue(listed());
    caller.value = create(CallerSchema, { procedures: [procs.listServices] });
    const root = mount(<ServersView project={P} />);
    await tick();
    expect(shown(root)).toBeUndefined();
    expect(watch).not.toHaveBeenCalled();
    expect(full.value).toBe(false);
  });

  it("asks a refused log again once the server has its first run", async () => {
    const list = vi.spyOn(api.services, "listServices").mockResolvedValue(listed());
    caller.value = local();
    const watch = vi.spyOn(api.services, "watchServiceLogs").mockImplementation((() =>
      (async function* () {
        throw new ConnectError("api was never started here, so it has no log", Code.NotFound);
      })()) as never);
    rename(logHref(P, { task: "FT-9", service: "api" }));
    const root = mount(<ServersView project={P} />);
    await tick(6);
    expect(root.querySelector(".f-serverlog [role=alert]")?.textContent).toBe("api was never started here, so it has no log");
    const before = watch.mock.calls.length;
    await refreshServers(P);
    await tick();
    expect(watch).toHaveBeenCalledTimes(before);

    watch.mockRestore();
    const again = logs();
    list.mockResolvedValue(listed({ runs: [run("api", "FT-9", ServiceState.STARTING, { run: "r9" })] }));
    await refreshServers(P);
    await tick(6);
    expect(again).toHaveBeenCalledTimes(1);
    expect(root.querySelector(".f-serverlog pre")?.textContent).toBe("api runs\n");
    expect(root.querySelector(".f-serverlog [role=alert]")).toBeNull();
  });
});

describe("the Apps row", () => {
  const paths = () => Object.values(rows()).flat().map((r) => r.page);

  it("is shown only for the open project's own services", () => {
    caller.value = local();
    setProject(P);
    expect(hasServers()).toBe(false);
    const before = paths();
    expect(before).not.toContain("apps");

    servers.value = { project: P, res: create(ListServicesResponseSchema, {}), error: "" };
    // a project that declares none has the rows it had
    expect(paths()).toEqual(before);

    servers.value = { project: P, res: listed(), error: "" };
    expect(paths()).toEqual([...before.slice(0, -1), "apps", "settings"]);

    // the old project's list stands until the new one's is read
    setProject("github.com/acme/gadgets");
    expect(paths()).toEqual(before);
  });

  it("is hidden from a token that cannot list services", () => {
    caller.value = create(CallerSchema, { procedures: [procs.board, procs.day, procs.listAsks] });
    setProject(P);
    servers.value = { project: P, res: listed(), error: "" };
    expect(paths()).not.toContain("apps");
  });
});

describe("the word for what a project runs", () => {
  /** What a person reads or hears of a part. */
  const words = (root: Element) =>
    [root.textContent, ...[...root.querySelectorAll("*")].flatMap((e) => ["aria-label", "title", "placeholder"].map((a) => e.getAttribute(a) ?? ""))].join("\n");

  it("is app on the page, in the log, on a task's page and in Home's links", async () => {
    caller.value = local();
    setProject(P);
    logs();
    const list = vi.spyOn(api.services, "listServices").mockResolvedValue(
      listed({ runs: [run("web", "FT-9", ServiceState.READY, { run: "r1", url: "http://localhost:3009" }), run("old", "FT-9", ServiceState.STOPPED, { run: "r2", declared: false })] }),
    );
    rename(logHref(P, { task: "FT-9", service: "web" }));
    const page = mount(<ServersView project={P} />);
    await tick(6);
    expect(words(page)).toContain("All apps");
    expect(words(page)).toContain("no longer declares this app");

    const res = listed();
    const card = mount(<CardServices runs={res.runs} outside={res.outside} project={P} changed={() => {}} />);
    const home = mount(<>{serversUp("FT-9")}</>);
    expect(words(home)).toContain("web, an app of FT-9");

    list.mockRejectedValue(new Error("offline"));
    await refreshServers(P);
    await tick();
    expect(words(page)).toContain("The apps were not read");
    for (const part of [page, card, home]) expect(words(part)).not.toMatch(/server/i);

    list.mockResolvedValue(listed({ runs: [] }));
    await refreshServers(P);
    await tick();
    expect(words(page)).toContain("No task has started an app");
    list.mockResolvedValue(create(ListServicesResponseSchema, {}));
    await refreshServers(P);
    await tick();
    expect(words(page)).toContain("This project declares no app");
    expect([...page.querySelectorAll(".f-empty code")].map((c) => c.textContent)).toEqual(["services", "project.md"]);
    expect(words(page)).not.toMatch(/server/i);
  });
});

describe("a task's servers on its cards", () => {
  it("draws the card's services with their actions, and nothing for a task with none", () => {
    caller.value = local();
    const res = listed();
    const root = mount(
      <CardServices runs={res.runs.slice(0, 2)} outside={res.outside} project={P} changed={() => {}} />,
    );
    expect(root.querySelector("h2")?.textContent).toBe("Apps");
    expect([...root.querySelectorAll("[data-service]")].map((r) => r.getAttribute("data-service"))).toEqual(["web", "api"]);
    expect(root.querySelector("[data-outside]")).not.toBeNull();
    // each log is on the Apps page, and one that never ran has none
    expect([...root.querySelectorAll("[data-key=log]")].map((a) => a.getAttribute("href"))).toEqual([
      logHref(P, { task: "FT-9", service: "web" }),
    ]);

    // a shared one has no group over it here, so the row says so
    const shared = mount(<CardServices runs={res.shared} outside={[]} project={P} changed={() => {}} />);
    expect(shared.textContent).toContain("Shared by every task. From f10 web");

    // the link is only for a token that may read both the list and the log
    for (const p of [[procs.listServices], [procs.serviceLogs]]) {
      caller.value = create(CallerSchema, { procedures: p });
      expect(mount(<CardServices runs={res.runs} outside={[]} project={P} changed={() => {}} />).querySelector("[data-key=log]")).toBeNull();
    }

    const none = mount(<CardServices runs={[]} outside={[]} project={P} changed={() => {}} />);
    expect(none.innerHTML).toBe("");
  });

  it("shows a chip for each server of the task that is up", () => {
    setProject(P);
    servers.value = { project: P, res: listed(), error: "" };

    const up = mount(<>{serversUp("ft-9")}</>);
    expect(up.querySelectorAll("a")).toHaveLength(1);
    expect(up.textContent).toContain("web");
    expect(up.querySelector("a")?.getAttribute("href")).toBe("http://localhost:3009");

    // one that starts answers nothing yet, so it is a word and no link
    servers.value = { project: P, res: listed({ runs: [run("web", "FT-9", ServiceState.STARTING, { url: "http://localhost:3009" })] }), error: "" };
    expect(serversUp("FT-9")).toEqual(["web is starting"]);

    // an exited one is not up, and a server started outside is
    expect(serversUp("FT-12")).toEqual([]);
    const outside = mount(<>{serversUp("FT-30")}</>);
    expect(outside.textContent).toContain("started outside f10");
    expect(outside.querySelector("a")?.getAttribute("href")).toBe("http://localhost:5173");
  });

  it("reads the services again on a service_changed event", async () => {
    vi.useFakeTimers();
    caller.value = local();
    const list = vi.spyOn(api.services, "listServices").mockResolvedValue(listed());
    // every event also reads the runs again, which is not this test's subject
    vi.spyOn(api.runs, "getRunStatus").mockResolvedValue({ runs: [] } as never);
    // the store reads the project last opened, which a visit sets
    setProject(P);
    list.mockClear();

    onEvent(create(EventSchema, { kind: "service_changed" }));
    await vi.advanceTimersByTimeAsync(1100);
    expect(list).toHaveBeenCalledWith({ project: P });
    // one read per change, the open page's included
    expect(list).toHaveBeenCalledTimes(1);
  });
});
