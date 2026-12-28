import { useEffect, useState } from "preact/hooks";

import { message, P } from "./api";
import { enableNotifications, notifyState } from "./notify";
import { onLink, route } from "./router";
import { caller, can, forgetToken, keepToken, takeCode, token } from "./session";
import { logo, Theme } from "./custom/theme";
import { api, live, openAsks, project, start } from "./store";
import { projectLabel } from "./format";
import { Agents } from "./views/Agents";
import { ArtifactView } from "./views/Artifact";
import { Board } from "./views/Board";
import { Capture } from "./views/Capture";
import { DayView } from "./views/Day";
import { DemoView } from "./views/Demo";
import { Home } from "./views/Home";
import { Inbox } from "./views/Inbox";
import { Login } from "./views/Login";
import { Me } from "./views/Me";
import { PickView } from "./views/Pick";
import { Start } from "./views/Start";
import { Status } from "./views/Status";
import { TaskView } from "./views/Task";

type Tab = { path: string; label: string; show: boolean; badge?: number };

function tabs(): Tab[] {
  const c = caller.value;
  return [
    { path: "/me", label: "My day", show: can(c, P.days) },
    { path: "/project", label: "Home", show: can(c, P.board) },
    { path: "/day", label: "Day", show: can(c, P.day) },
    { path: "/runs", label: "Runs", show: can(c, P.status) },
    { path: "/agents", label: "Agents", show: can(c, P.listAgents) && can(c, P.listWorkspaces) },
    { path: "/inbox", label: "Inbox", show: can(c, P.listAsks), badge: openAsks.value?.length },
    { path: "/board", label: "Changes", show: can(c, P.board) },
    { path: "/start", label: "Start", show: can(c, P.start) },
    { path: "/capture", label: "Capture", show: can(c, P.createTask) },
  ].filter((t) => t.show);
}

/** landing is the page `/` shows: the home of the project last opened, else
 * the runs, which need no project picked. */
export function landing(): string {
  return project.value && can(caller.value, P.board) ? "/project" : "/runs";
}

function Page() {
  const { path, q } = route.value;
  const get = (k: string) => q.get(k) ?? "";
  // a link made before the pages shared one name for the project says root
  const proj = get("p") || get("root");
  switch (path === "/" ? landing() : path) {
    case "/project":
      return <Home project={proj} />;
    case "/me":
      return <Me groups={q.getAll("g")} />;
    case "/day":
      return <DayView project={proj} date={get("d")} builtin={get("builtin") === "1"} />;
    case "/pick":
      return <PickView id={get("id")} />;
    case "/inbox":
      return <Inbox />;
    case "/agents":
      return <Agents />;
    case "/board":
      return <Board project={proj} />;
    case "/start":
      return <Start />;
    case "/capture":
      return <Capture />;
    case "/task":
      return <TaskView root={proj} task={get("t")} />;
    case "/demo":
      return <DemoView root={proj} task={get("t")} />;
    case "/artifact":
      return <ArtifactView root={proj} task={get("t")} kind={get("k")} name={get("n")} />;
    default:
      return <Status />;
  }
}

function Nav() {
  const here = route.value.path === "/" ? landing() : route.value.path;
  return (
    <nav class="tabs">
      {tabs().map((t) => (
        <a key={t.path} href={t.path} class={here === t.path ? "on" : ""}>
          {t.label}
          {!!t.badge && <span class="badge">{t.badge}</span>}
        </a>
      ))}
    </nav>
  );
}

function Shell() {
  useEffect(() => start(), []);
  const c = caller.value;
  return (
    <div class="shell" onClick={onLink}>
      <Theme landing={landing()} />
      <header class="top">
        <a href="/" class="brand">
          {logo.value ? <img src={logo.value} alt={projectLabel(project.value) || "Home"} /> : "f10"}
        </a>
        <span class={`live ${live.value}`} title={`events: ${live.value}`} />
        <span class="muted small who">{c?.local ? "local" : c?.token}</span>
        {notifyState.value === "default" && (
          <button class="link" onClick={() => void enableNotifications()}>
            Notify me
          </button>
        )}
        <button class="link" onClick={forgetToken}>
          Sign out
        </button>
      </header>
      <aside class="side">
        <Nav />
      </aside>
      <main class="main">
        <Page />
      </main>
      <footer class="bottom">
        <Nav />
      </footer>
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
  const [code] = useState(takeCode);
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
