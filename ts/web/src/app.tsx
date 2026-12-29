import { useEffect, useRef, useState } from "preact/hooks";

import { message } from "./api";
import { Theme } from "./custom/theme";
import { EmptyState } from "./kit/EmptyState";
import { onLink, projectIn, rename, route } from "./router";
import { caller, keepToken, takeCode, token } from "./session";
import { useCounts } from "./shell/counts";
import { AllKeys, KeyBar } from "./shell/KeyBar";
import { useShortcuts } from "./shell/keys";
import { Leaving } from "./shell/Leaving";
import { isOfOne, landing, pageHref, placeOf } from "./shell/pages";
import { PageTabs } from "./shell/PageTabs";
import "./shell/shell.css";
import { TabBar } from "./shell/TabBar";
import { TypedProject } from "./shell/TypedProject";
import { api, bind, hasServers, project, projectsRead, serversOf, start } from "./store";
import { Agents } from "./views/Agents";
import { ArtifactView } from "./views/Artifact";
import { Board } from "./views/Board";
import { Capture } from "./views/Capture";
import { DayView } from "./views/Day";
import { DemoView } from "./views/Demo";
import { CandidatesView } from "./views/Candidates";
import { Inbox } from "./views/Inbox";
import { Login } from "./views/Login";
import { PickView } from "./views/Pick";
import { ServersView } from "./views/Servers";
import { Start } from "./views/Start";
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
    case "/day":
      return <DayView project={proj} date={get("d")} builtin={get("builtin") === "1"} />;
    case "/pick":
      return <PickView id={get("id")} />;
    case "/agents":
      return <Agents />;
    case "/servers":
      return <ServersView project={proj} />;
    case "/board":
      return <Board project={proj} />;
    case "/start":
      return <Start project={proj} />;
    case "/capture":
      return <Capture project={proj} />;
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
  if (projectsRead.value === "loading") return <p class="muted">Loading…</p>;
  return (
    <EmptyState title="No project is open" action={<TypedProject />}>
      <p>Run f10 dashboard in a project, or open one here.</p>
    </EmptyState>
  );
}

/** useAddress writes the project into an address that names none, so Back, a bookmark and a notification find it. */
function useAddress() {
  const { path, q } = route.value;
  const proj = project.value;
  useEffect(() => {
    if (!proj || projectIn(q) || isOfOne(path)) return;
    const named = new URLSearchParams(q);
    named.set("p", proj);
    rename(`${path}?${named}`);
  }, [path, q, proj]);
}

/**
 * useServersLeft moves a switch on from Servers to Today, once the new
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
  useServersLeft();
  useCounts();
  useShortcuts();
  return (
    <div class="f-shell" onClick={onLink}>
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
    </div>
  );
}

/**
 * signIn exchanges the address's one-time code for the local listener's
 * token and keeps it once the daemon accepts it. A code the daemon refuses
 * leaves the session as it was, so a stored token still stands.
 */
export async function signIn(code: string): Promise<void> {
  const { token: t } = await api.daemon.exchangeDashboardCode({ code });
  if (!t) throw new Error("the daemon gave no session for this link");
  const res = await api.daemon.hello({}, { headers: { Authorization: `Bearer ${t}` } });
  if (!res.caller) throw new Error("the daemon did not say who this session is");
  keepToken(t, res.caller);
}

/** App takes a code from the address, else asks who the stored token is, before anything else loads. */
export function App() {
  const [error, setError] = useState("");
  const [attempt, setAttempt] = useState(0);
  // a link that signs in and names a project is the dashboard command's, and the tab is notified of that project alone
  const [code] = useState(() => {
    const taken = takeCode();
    if (taken && projectIn(new URLSearchParams(location.search))) bind();
    return taken;
  });
  const [exchanging, setExchanging] = useState(!!code);

  useEffect(() => {
    if (!code) return;
    signIn(code)
      .catch((e) => {
        // a spent or expired code: the stored token, if any, is asked next
        if (!token.value) setError(message(e));
      })
      .finally(() => setExchanging(false));
  }, [code]);

  useEffect(() => {
    if (exchanging || !token.value || caller.value) return;
    setError("");
    api.daemon
      .hello({})
      .then((res) => {
        caller.value = res.caller ?? null;
      })
      .catch((e) => {
        // a refused token signs out through the interceptor; anything else keeps it
        setError(message(e));
      });
  }, [token.value, attempt, exchanging]);

  if (exchanging) {
    return (
      <main class="login">
        <div class="card">
          <p class="muted">Signing in…</p>
        </div>
      </main>
    );
  }
  if (!token.value) return <Login note={error} />;
  if (!caller.value) {
    return (
      <main class="login">
        <div class="card">
          <p class="muted">{error ? `The daemon did not answer: ${error}` : "Connecting…"}</p>
          {error && <button onClick={() => setAttempt(attempt + 1)}>Try again</button>}
        </div>
      </main>
    );
  }
  return <Shell />;
}
