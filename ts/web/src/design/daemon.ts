import { clone, create } from "@bufbuild/protobuf";
import { Code, ConnectError, createRouterTransport } from "@connectrpc/connect";

import { AgentService } from "../../../gen/agents/v1/agents_pb";
import { InboxService } from "../../../gen/agents/v1/asks_pb";
import { ArtifactService } from "../../../gen/f10/v1/artifacts_pb";
import { BoardService } from "../../../gen/f10/v1/board_pb";
import { BundleService } from "../../../gen/f10/v1/bundle_pb";
import { type Caller, CallerSchema, DaemonService } from "../../../gen/f10/v1/daemon_pb";
import { type Day, DaySchema, DayService } from "../../../gen/f10/v1/day_pb";
import { EventService } from "../../../gen/f10/v1/events_pb";
import { NowService } from "../../../gen/f10/v1/now_pb";
import { ProjectService, SettingsSchema } from "../../../gen/f10/v1/projects_pb";
import { RecordKind, RecordService } from "../../../gen/f10/v1/records_pb";
import { RunService } from "../../../gen/f10/v1/runs_pb";
import { ServiceService } from "../../../gen/f10/v1/services_pb";
import { TaskService } from "../../../gen/f10/v1/tasks_pb";
import { clientsOver, P as PROC } from "../api";
import { matches } from "../kit/options";
import { caller } from "../session";
import { formed, onDevice, SampleFiles } from "../settings/sample";
import { api, openProject, projects } from "../store";
import * as s from "./samples";

/** How the sample daemon answers. "loading" never does, and "failed" refuses. "workday" is a project with working days. "question" and "quiet" are days on which only a question, or nothing, needs the person. */
export type Mood = "full" | "empty" | "loading" | "failed" | "read-only" | "workday" | "question" | "quiet";

const READS = [
  PROC.status, PROC.readTask, PROC.listAsks, PROC.artifacts, PROC.card, PROC.findTasks, PROC.board, PROC.now, PROC.finished, PROC.day, PROC.candidates, PROC.pick,
  PROC.projects, PROC.resolve, PROC.dashboard, PROC.dashboardFile, PROC.events, PROC.follow, PROC.listAgents, PROC.listWorkspaces, PROC.listServices,
  PROC.browse, PROC.getRecord, PROC.settings,
];
const everything = create(CallerSchema, { local: true });
const reader: Caller = create(CallerSchema, { token: "phone", scopes: ["read"], procedures: READS });

const pause = () => new Promise((r) => setTimeout(r, 400));

/** resolveProject knows the listed projects, and two that share a name. */
function resolveProject({ project: want }: { project: string }) {
  if (want === "pier") return { choices: s.piers };
  const project = s.projects.find((p) => p.slug === want || p.checkout === want);
  if (!project) throw new ConnectError(`no project is called ${want}`, Code.NotFound);
  return { project };
}

/** transport is a daemon in the page's memory. Nothing it is asked leaves the page. */
function transport(mood: Mood) {
  const has = mood !== "empty";
  let day: Day = mood === "question" || mood === "quiet" ? s.quietDay : has ? s.day : s.emptyDay;
  const drawn = () => (mood === "workday" ? s.onWorkday(s.nowFrom(day)) : s.nowFrom(day));
  let asks = mood === "question" ? [s.oneQuestion] : has && mood !== "quiet" ? [s.ask, s.oneQuestion] : [];
  /** read answers a read by the mood. */
  const read = <T>(answer: T): Promise<T> => {
    if (mood === "loading") return new Promise<T>(() => {});
    if (mood === "failed") return Promise.reject(new ConnectError("the daemon is restarting", Code.Unavailable));
    return Promise.resolve(answer);
  };
  const act = async <T>(answer: T): Promise<T> => {
    await pause();
    return answer;
  };
  const files = formed(new SampleFiles(clone(SettingsSchema, s.settings)));
  const runAt = (task: string) => s.runs.filter((r) => r.run?.task === task);
  const service = (names: string[]) => ({ runs: [...s.servers, s.shared].filter((r) => names.includes(r.service)) });

  return createRouterTransport(({ service: serve }) => {
    serve(DaemonService, { hello: () => read({ caller: everything }) });
    serve(DayService, {
      getDay: () => read({ day: s.pastDay }),
      getCandidates: (r) =>
        read({ candidates: has ? s.candidates.filter((c) => `${c.task?.id} ${c.task?.title}`.toLowerCase().includes(r.query.toLowerCase())) : [], hidden: has ? s.hiddenCandidates : [], readAt: s.min(4) }),
      markCandidate: () => act({}),
      getPick: () => read({ pick: has ? s.pick : undefined }),
      answerPick: () => act({ pick: s.answeredPick, won: true }),
    });
    serve(NowService, {
      getFinished: () => read({ tasks: has ? s.landed : [] }),
      getNow: () => read({ now: drawn() }),
      editNow: async (r) => {
        const c = r.edit?.change;
        const id = r.edit?.task ?? "";
        const patch = (o: Partial<Day["tasks"][number]>) => day.tasks.map((t) => (t.task?.id === id ? { ...t, ...o } : t));
        const tasks = {
          order: () => (c?.case === "order" && c.value.tasks.length ? [...day.tasks.filter((t) => !c.value.tasks.includes(t.task!.id)), ...c.value.tasks.flatMap((i) => day.tasks.filter((t) => t.task?.id === i))] : day.tasks),
          group: () => patch({ group: String(c?.value) }),
          note: () => patch({ note: String(c?.value) }),
          removed: () => day.tasks.filter((t) => t.task?.id !== id),
        };
        const change = c?.case as keyof typeof tasks | undefined;
        day = create(DaySchema, { ...day, handOrder: change === "order" ? c?.case === "order" && c.value.tasks.length > 0 : day.handOrder, tasks: change && tasks[change] ? tasks[change]() : day.tasks });
        return act({ now: drawn() });
      },
      putOff: (r) => {
        day = create(DaySchema, { ...day, tasks: day.tasks.filter((t) => t.task?.id !== r.task) });
        return act({ now: drawn() });
      },
    });
    serve(BoardService, { getBoard: () => read({ board: has ? s.board : s.emptyBoard, saved: true }) });
    serve(BundleService, { signOff: () => act({}), editBundle: () => act({}) });
    serve(RunService, {
      getRunStatus: (r) => read(r.task ? { runs: runAt(r.task) } : { runs: has ? s.runs : [] }),
      start: (r) => act({ task: r.token, branch: `${r.token}/a-branch`, batch: 13 }),
      resume: () => act({ batch: 13 }),
      forward: () => act({}),
      finish: (r) => act(r.preview ? { preview: s.preview() } : { commit: "4ff1d34aa0" }),
      declarePart: () => act({ declared: true }),
    });
    serve(ArtifactService, {
      getTaskCard: () => read({ card: has ? s.card : s.bareCard }),
      getFindingFix: () => read(s.fix),
      browseArtifacts: (r) => {
        const own = ["demo", "plan", "findings", "explain", "audit"];
        const all = (has ? s.artifacts : []).filter((a) => {
          const kind = a.key!.kindName;
          return (!r.filter || r.filter === kind || (r.filter === "other" && !own.includes(kind))) && matches(`${a.title} ${a.task?.id ?? ""} ${a.label}`, r.query);
        });
        return read({ artifacts: all.slice(0, r.limit || 50), total: all.length });
      },
      getArtifactNotes: (r) => read({ notes: s.artifactNotes.filter((n) => r.artifacts.some((k) => k.kindName === n.key!.kindName && k.keptAs === n.key!.keptAs && k.name === n.key!.name)) }),
      getArtifact: (r) => r.kindName === "demo" ? read({ artifact: { kindName: "demo", name: r.name, title: "Demo report", contentType: "text/html" }, content: new TextEncoder().encode(s.demoReport) }) : read({ artifact: { kindName: r.kindName || "plan", name: r.name, title: "Plan", contentType: "text/markdown" }, content: new TextEncoder().encode(s.planText) }),
    });
    serve(RecordService, {
      getRecord: (r) => read(r.kind === RecordKind.AUDIT ? s.audit : ([s.oldExplain, s.firstExplain].find((x) => x.record?.name === r.name) ?? s.explain)),
    });
    serve(TaskService, {
      getTask: () => read({ task: s.task }),
      createTask: (r) => act({ task: s.ref("HB-260", r.title) }),
      getNewTaskDefaults: () => act({ assignee: "ines-m" }),
      findTasks: (r) => {
        if (r.tracker && mood === "failed") throw new ConnectError("GitHub is rate limited until 14:20", Code.Unavailable);
        const known = has ? [...s.found, ...(r.tracker ? s.foundOnTracker : [])] : [];
        return read({ tasks: known.filter((t) => matches(`${t.id} ${t.title}`, r.query)), tracker: "GitHub" });
      },
    });
    serve(InboxService, {
      listAsks: () => read({ open: asks, answered: has ? [s.answered] : [] }),
      answerAsk: async (r) => {
        asks = asks.filter((a) => a.id !== r.id);
        return act({ delivered: true });
      },
    });
    serve(AgentService, {
      listAgents: () => read({ agents: has ? s.agents : [] }),
      listWorkspaces: () => read({ workspaces: has ? s.workspaces : [] }),
      sendText: () => act({}),
    });
    serve(ServiceService, {
      listServices: () => read(has ? s.services : {}),
      startService: (r) => act(service(r.services)),
      stopService: (r) => act(service(r.services)),
      restartService: (r) => act(service(r.services)),
      watchServiceLogs: async function* (_r, ctx) {
        yield { text: `${s.log}\n`, run: "web", offset: 1n };
        await new Promise((done) => ctx.signal.addEventListener("abort", done));
      },
    });
    serve(ProjectService, { listProjects: () => ({ projects: s.projects }), resolveProject, getDashboard: () => ({}), getSettings: async () => read({ settings: mood === "read-only" ? onDevice(await files.read()) : await files.read() }), changeSetting: async (r) => { await pause(); return files.change(r); }, checkSetting: (r) => files.check(r) });
    serve(EventService, {
      follow: () => ({
        sources: [
          { name: "host", answeredAt: s.min(1), ...(mood === "failed" && { error: "GitHub is rate limited" }) },
          { name: "tracker", answeredAt: s.min(3) },
        ],
      }),
      watchEvents: async function* (_r, ctx) {
        yield { cursor: "1" };
        await new Promise((done) => ctx.signal.addEventListener("abort", done));
      },
    });
  });
}

/** samples puts the sample project and its daemon in place of the real ones, for the whole document. */
export function samples(mood: Mood = "full") {
  Object.assign(api, clientsOver(transport(mood)));
  caller.value = mood === "read-only" ? reader : everything;
  projects.value = s.projects;
  openProject(s.projects[0]);
}
