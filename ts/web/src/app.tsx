import { useEffect, useRef, useState } from "preact/hooks";

import { RecordKind } from "../../gen/f10/v1/records_pb";
import { message, refusedForGood, unauthenticated } from "./api";
import { Theme } from "./custom/theme";
import { EmptyState } from "./kit/EmptyState";
import { Skeleton } from "./kit/Skeleton";
import { onLink, projectIn, rename, route } from "./router";
import { caller, keepToken, takeCode, token } from "./session";
import { useCounts } from "./shell/counts";
import { full } from "./shell/full";
import { AllKeys, KeyBar } from "./shell/KeyBar";
import { useShortcuts } from "./shell/keys";
import { Leaving } from "./shell/Leaving";
import { isOfOne, landing, pageHref, PANEL_AT, placeOf } from "./shell/pages";
import { PageTabs } from "./shell/PageTabs";
import { PanelHost } from "./shell/PanelHost";
import { usePanelAddress } from "./shell/panels";
import "./shell/shell.css";
import { SignIn } from "./shell/SignIn";
import { TabBar } from "./shell/TabBar";
import { TypedProject } from "./shell/TypedProject";
import { api, bind, hasServers, project, projectsRead, serversOf, start } from "./store";
import { Agents } from "./views/Agents";
import { ArtifactView } from "./views/Artifact";
import { AuditView } from "./views/Audit";
import { Board } from "./views/Board";
import { FinishedView } from "./views/Finished";
import { NowView } from "./views/Now";
import { DemoView } from "./views/Demo";
import { ExplainView } from "./views/Explain";
import { CandidatesView } from "./views/Candidates";
import { Inbox } from "./views/Inbox";
import { PickView } from "./views/Pick";
import { RecordsView } from "./views/Records";
import { ServersView } from "./views/Servers";
import { SettingsView } from "./views/Settings";
import { TaskView } from "./views/Task";

function Page() {
  const { path, q } = route.value;
  const get = (k: string) => q.get(k) ?? "";
  const proj = project.value;
  const place = placeOf(path);
  // a pick names its own projects, and the asks and agents of no listed one show in every tab
  if (!proj && !["/pick", "/inbox", "/agents"].includes(place)) return <NoProject />;
  // a run is found by the project the address names, which may be a checkout's path
  const root = projectIn(q) || proj;
  switch (place) {
    case "/candidates":
      return <CandidatesView project={proj} />;
    case "/now":
      return <NowView project={proj} builtin={get("builtin") === "1"} />;
    case "/finished":
      return <FinishedView key={`${get("d")} ${get("until")}`} project={proj} date={get("d")} until={get("until")} builtin={get("builtin") === "1"} />;
    case "/pick":
      return <PickView id={get("id")} />;
    case "/agents":
      return <Agents />;
    case "/servers":
      return <ServersView project={proj} />;
    case "/settings":
      return <SettingsView project={proj} />;
    case "/board":
      return <Board project={proj} />;
    case "/explains":
      return <RecordsView project={proj} kind={RecordKind.EXPLAIN} query={get("q")} />;
    case "/audits":
      return <RecordsView project={proj} kind={RecordKind.AUDIT} query={get("q")} />;
    case "/explain":
      return <ExplainView project={proj} name={get("n")} run={get("run")} />;
    case "/audit":
      return <AuditView project={proj} name={get("n")} />;
    case "/task":
      return <TaskView root={root} task={get("t")} />;
    case "/demo":
      return <DemoView root={root} task={get("t")} />;
    case "/artifact":
      return <ArtifactView root={root} task={get("t")} kind={get("k")} name={get("n")} />;
    default:
      return <Inbox />;
  }
}

function NoProject() {
  if (projectsRead.value === "loading") return <Skeleton of="rows" />;
  return (
    <EmptyState title="No project is open" action={<TypedProject />}>
      <p>Run f10 web in a project, or open one here.</p>
    </EmptyState>
  );
}

/** useAddress writes the project into an address that names none, so Back, a bookmark and a notification find it. */
function useAddress() {
  const { path, q } = route.value;
  const proj = project.value;
  useEffect(() => {
    // the address as it is now: a page opened since this was drawn must not be taken back
    const now = route.peek();
    if (!proj || projectIn(now.q) || isOfOne(now.path) || PANEL_AT[now.path]) return;
    const named = new URLSearchParams(now.q);
    named.set("p", proj);
    rename(`${now.path}?${named}`);
  }, [path, q, proj]);
}

/**
 * useServersLeft moves a switch on from Servers to Now, once the new
 * project turns out to have none. A Servers page opened by hand stays, and
 * says which key the project lacks.
 */
function useServersLeft() {
  const proj = project.value;
  const place = placeOf(route.value.path);
  const before = useRef(proj);
  const [switched, setSwitched] = useState("");
  useEffect(() => {
    if (before.current && before.current !== proj) setSwitched(place === "/servers" ? proj : "");
    before.current = proj;
  }, [proj]);
  const none = switched === proj && place === "/servers" && !!serversOf() && !hasServers();
  useEffect(() => {
    if (none) rename(pageHref(landing()));
  }, [none]);
  // the page opened again by hand is no switch
  useEffect(() => {
    if (place !== "/servers") setSwitched("");
  }, [place]);
}

export function Shell() {
  useEffect(() => start(), []);
  useAddress();
  usePanelAddress();
  useServersLeft();
  useCounts();
  useShortcuts();
  return (
    <div class={full.value ? "f-shell full" : "f-shell"} onClick={onLink}>
      <Theme />
      <PageTabs />
      <Leaving />
      <main class="f-main">
        {/* keyed, so a switch drops the old project's rows, searches and late answers at once */}
        <Page key={project.value} />
      </main>
      <KeyBar />
      <TabBar />
      <AllKeys />
      <PanelHost />
    </div>
  );
}

/**
 * linkSignIn signs in with an f10 web link's one-time code, and may be
 * called again after a failure. The daemon spends the code on the first
 * exchange, so the token it gave is held here until the daemon says whose it
 * is, and only then kept.
 */
export function linkSignIn(code: string): () => Promise<void> {
  let given = "";
  return async () => {
    if (!given) given = (await api.daemon.exchangeDashboardCode({ code })).token;
    if (!given) throw new Error("the daemon gave no session for this link");
    const res = await api.daemon.hello({}, { headers: { Authorization: `Bearer ${given}` } });
    if (!res.caller) throw new Error("the daemon did not say who this session is");
    keepToken(given, res.caller);
  };
}

/** askWho asks who the stored token is. A refused one is dropped on the way. */
async function askWho(): Promise<void> {
  const res = await api.daemon.hello({});
  if (!res.caller) throw new Error("the daemon did not say who this session is");
  caller.value = res.caller;
}

/** App takes a code from the address, else asks who the stored token is, before anything else loads. */
export function App() {
  // a link that signs in and names a project is the f10 web command's, and the tab is notified of that project alone
  const [link, setLink] = useState(() => {
    const code = takeCode();
    if (code && projectIn(new URLSearchParams(location.search))) bind();
    return code ? { signIn: linkSignIn(code) } : null;
  });
  const [note, setNote] = useState("");
  const [failed, setFailed] = useState("");
  const [busy, setBusy] = useState(false);
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    // a pasted token signs in without this effect
    if (caller.value) setNote("");
    if (caller.value || (!link && !token.value)) return;
    setBusy(true);
    (link ? link.signIn() : askWho())
      .then(() => {
        // a later sign-out has its own reason
        setNote("");
        setFailed("");
        setLink(null);
      })
      .catch((e) => {
        if (!link && unauthenticated(e)) return setFailed("");
        if (!link || !refusedForGood(e)) return setFailed(message(e));
        // a spent or expired code: the stored token, if any, is asked next
        setNote(message(e));
        setFailed("");
        setLink(null);
      })
      .finally(() => setBusy(false));
  }, [link, token.value, attempt]);

  if (caller.value) return <Shell />;
  const trying = (link || token.value) && { link: !!link, failed, busy, onRetry: () => setAttempt(attempt + 1) };
  return <SignIn attempt={trying || undefined} note={note} />;
}
