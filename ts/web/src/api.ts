import {
  Code,
  ConnectError,
  createClient,
  type Client,
  type Interceptor,
  type Transport,
} from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";
import type { DescService } from "@bufbuild/protobuf";

import { AgentService } from "../../gen/agents/v1/agents_pb";
import { InboxService } from "../../gen/agents/v1/asks_pb";
import { ArtifactService } from "../../gen/f10/v1/artifacts_pb";
import { RefusalSchema } from "../../gen/f10/v1/caller_pb";
import { BoardService } from "../../gen/f10/v1/board_pb";
import { BundleService } from "../../gen/f10/v1/bundle_pb";
import { DaemonService } from "../../gen/f10/v1/daemon_pb";
import { DayService } from "../../gen/f10/v1/day_pb";
import { NowService } from "../../gen/f10/v1/now_pb";
import { EventService } from "../../gen/f10/v1/events_pb";
import { ExplainService } from "../../gen/f10/v1/explains_pb";
import { ProjectService } from "../../gen/f10/v1/projects_pb";
import { RecordService } from "../../gen/f10/v1/records_pb";
import { RunService } from "../../gen/f10/v1/runs_pb";
import { ServiceService } from "../../gen/f10/v1/services_pb";
import { TaskService } from "../../gen/f10/v1/tasks_pb";

/** proc is a method's Connect procedure, the name the server's scopes use. */
export function proc(service: DescService, method: string): string {
  const m = service.methods.find((x) => x.localName === method || x.name === method);
  if (!m) throw new Error(`${service.typeName} has no method ${method}`);
  return `/${service.typeName}/${m.name}`;
}

/** The procedures the screens gate on. */
export const P = {
  status: proc(RunService, "getRunStatus"),
  forward: proc(RunService, "forward"),
  start: proc(RunService, "start"),
  startSkill: proc(RunService, "startSkill"),
  closeSkill: proc(RunService, "closeSkill"),
  skillRuns: proc(RunService, "listSkillRuns"),
  resume: proc(RunService, "resume"),
  finish: proc(RunService, "finish"),
  declarePart: proc(RunService, "declarePart"),
  createTask: proc(TaskService, "createTask"),
  newTaskDefaults: proc(TaskService, "getNewTaskDefaults"),
  readTask: proc(TaskService, "getTask"),
  listAsks: proc(InboxService, "listAsks"),
  answerAsk: proc(InboxService, "answerAsk"),
  artifacts: proc(ArtifactService, "listArtifacts"),
  card: proc(ArtifactService, "getTaskCard"),
  findingFix: proc(ArtifactService, "getFindingFix"),
  findTasks: proc(TaskService, "findTasks"),
  board: proc(BoardService, "getBoard"),
  day: proc(DayService, "getDay"),
  now: proc(NowService, "getNow"),
  finished: proc(NowService, "getFinished"),
  editNow: proc(NowService, "editNow"),
  putOff: proc(NowService, "putOff"),
  candidates: proc(DayService, "getCandidates"),
  markCandidate: proc(DayService, "markCandidate"),
  signOff: proc(BundleService, "signOff"),
  editBundle: proc(BundleService, "editBundle"),
  pick: proc(DayService, "getPick"),
  answerPick: proc(DayService, "answerPick"),
  projects: proc(ProjectService, "listProjects"),
  resolve: proc(ProjectService, "resolveProject"),
  dashboard: proc(ProjectService, "getDashboard"),
  dashboardFile: proc(ProjectService, "getDashboardFile"),
  settings: proc(ProjectService, "getSettings"),
  events: proc(EventService, "watchEvents"),
  follow: proc(EventService, "follow"),
  listAgents: proc(AgentService, "listAgents"),
  listWorkspaces: proc(AgentService, "listWorkspaces"),
  sendText: proc(AgentService, "sendText"),
  listServices: proc(ServiceService, "listServices"),
  startService: proc(ServiceService, "startService"),
  stopService: proc(ServiceService, "stopService"),
  restartService: proc(ServiceService, "restartService"),
  listRecords: proc(RecordService, "listRecords"),
  getRecord: proc(RecordService, "getRecord"),
  explain: proc(ExplainService, "startExplain"),
  askExplain: proc(ExplainService, "askExplain"),
  stopExplain: proc(ExplainService, "stopExplain"),
  explainRuns: proc(ExplainService, "listExplainRuns"),
  auditWindow: proc(RecordService, "getAuditWindow"),
  serviceLogs: proc(ServiceService, "watchServiceLogs"),
};

/**
 * bearer adds the device token to every call, and reports a refused token,
 * so a revoked device returns to the login screen. A call that names its
 * own token is trying one the page has not kept yet: it goes out as
 * written, and its refusal says nothing about the stored one.
 */
export function bearer(token: () => string | null, refused: () => void): Interceptor {
  return (next) => async (req) => {
    // an f10 web link's code is refused on its own account too
    const own = req.header.has("Authorization") || req.method === DaemonService.method.exchangeDashboardCode;
    const t = token();
    if (t && !own) req.header.set("Authorization", `Bearer ${t}`);
    try {
      return await next(req);
    } catch (e) {
      if (!own && ConnectError.from(e).code === Code.Unauthenticated) refused();
      throw e;
    }
  };
}

export type Clients = {
  daemon: Client<typeof DaemonService>;
  runs: Client<typeof RunService>;
  tasks: Client<typeof TaskService>;
  board: Client<typeof BoardService>;
  day: Client<typeof DayService>;
  now: Client<typeof NowService>;
  bundle: Client<typeof BundleService>;
  events: Client<typeof EventService>;
  artifacts: Client<typeof ArtifactService>;
  projects: Client<typeof ProjectService>;
  asks: Client<typeof InboxService>;
  agents: Client<typeof AgentService>;
  services: Client<typeof ServiceService>;
  records: Client<typeof RecordService>;
  explains: Client<typeof ExplainService>;
};

export function clientsOver(transport: Transport): Clients {
  return {
    daemon: createClient(DaemonService, transport),
    runs: createClient(RunService, transport),
    tasks: createClient(TaskService, transport),
    board: createClient(BoardService, transport),
    day: createClient(DayService, transport),
    now: createClient(NowService, transport),
    bundle: createClient(BundleService, transport),
    events: createClient(EventService, transport),
    artifacts: createClient(ArtifactService, transport),
    projects: createClient(ProjectService, transport),
    asks: createClient(InboxService, transport),
    agents: createClient(AgentService, transport),
    services: createClient(ServiceService, transport),
    records: createClient(RecordService, transport),
    explains: createClient(ExplainService, transport),
  };
}

/** clients talks to the daemon that served this page. */
export function clients(token: () => string | null, refused: () => void): Clients {
  return clientsOver(
    createConnectTransport({
      baseUrl: location.origin,
      interceptors: [bearer(token, refused)],
    }),
  );
}

/** unauthenticated says the daemon answered and refused the token or the code, so sending it again cannot help. */
export function unauthenticated(e: unknown): boolean {
  return ConnectError.from(e).code === Code.Unauthenticated;
}

/** refusedForGood says the daemon answered no, where any other failure may pass. */
export function refusedForGood(e: unknown): boolean {
  return unauthenticated(e) || ConnectError.from(e).code === Code.PermissionDenied;
}

export function notFound(e: unknown): boolean {
  return ConnectError.from(e).code === Code.NotFound;
}

/** message is an error as one line for the screen. */
export function message(e: unknown): string {
  const ce = ConnectError.from(e);
  return allowed(ce, ce.rawMessage);
}

const allowed = (e: ConnectError, text: string) => (e.code === Code.PermissionDenied ? `Not allowed: ${text}` : text);

/** A Refusal is why a call was turned down and, where the daemon names one, what fixes it. */
export type Refusal = { reason: string; fix: string };

/** refusal is an error's reason and its fix, which the daemon adds apart from the message. */
export function refusal(e: unknown): Refusal {
  const ce = ConnectError.from(e);
  const [told] = ce.findDetails(RefusalSchema);
  return told ? { reason: allowed(ce, told.reason), fix: told.fix } : { reason: message(e), fix: "" };
}
