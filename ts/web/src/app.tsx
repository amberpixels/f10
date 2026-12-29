import { useEffect, useState } from "preact/hooks";

import { message, P } from "./api";
import { enableNotifications, notifyState } from "./notify";
import { onLink, route } from "./router";
import { caller, can, forgetToken, keepToken, takeCode, token } from "./session";
import { logo, Theme } from "./custom/theme";
import { api, bind, hasServers, live, openAsks, project, start } from "./store";
import { projectLabel } from "./format";
import { Agents } from "./views/Agents";
import { ArtifactView } from "./views/Artifact";
import { Board } from "./views/Board";
import { Capture } from "./views/Capture";
import { DayView } from "./views/Day";
import { DemoView } from "./views/Demo";
import { CandidatesView } from "./views/Candidates";
import { boundAsks, Inbox } from "./views/Inbox";
import { Login } from "./views/Login";
import { PickView } from "./views/Pick";
import { ServersView } from "./views/Servers";
import { Start } from "./views/Start";
import { TaskView } from "./views/Task";

export type Tab = { path: string; label: string; show: boolean; badge?: number };

function tabs(): Tab[] {
  const c = caller.value;
  return [
    // the pool took the home's place and its address, so a saved link still opens
    { path: "/project", label: "Candidates", show: can(c, P.candidates) },
    { path: "/day", label: "Today", show: can(c, P.day) },
    { path: "/agents", label: "Agents", show: can(c, P.listAgents) && can(c, P.listWorkspaces) },
    // only for a project with services, so every other project's tabs are as they were
    { path: "/servers", label: "Servers", show: can(c, P.listServices) && hasServers() },
    { path: "/inbox", label: "Inbox", show: can(c, P.listAsks), badge: boundAsks(openAsks.value)?.length },
    { path: "/board", label: "Changes", show: can(c, P.board) },
    { path: "/start", label: "Start", show: can(c, P.start) },
    { path: "/capture", label: "Capture", show: can(c, P.createTask) },
  ].filter((t) => t.show);
}

/** barFirst is the pages a phone's bottom bar keeps, most used first. */
const barFirst = ["/day", "/project", "/inbox", "/agents"];

/**
 * barOf splits the tabs for a phone's bottom bar, which fits five entries:
 * the four that rank first, and the rest for "More". Five or fewer all fit.
 */
export function barOf(all: Tab[]): { bar: Tab[]; more: Tab[] } {
  if (all.length <= 5) return { bar: all, more: [] };
  const rank = (t: Tab) => {
    const at = barFirst.indexOf(t.path);
    return at < 0 ? barFirst.length : at;
  };
  const ranked = [...all].sort((a, b) => rank(a) - rank(b));
  return { bar: ranked.slice(0, 4), more: ranked.slice(4) };
}

/** landing is the page `/` shows: the home of the project last opened, else
 * the inbox, which needs no project picked. */
export function landing(): string {
  const c = caller.value;
  if (project.value && can(c, P.candidates)) return "/project";
  return "/inbox";
}

/** placeOf is the page a path shows. `/` and a path no page has, such as the
 * old Runs page's and the old page of every project's Day, show the landing page. */
export function placeOf(path: string): string {
  return PAGES.includes(path) ? path : landing();
}

const PAGES = ["/project", "/candidates", "/day", "/pick", "/inbox", "/agents", "/servers", "/board", "/start", "/capture", "/task", "/demo", "/artifact"];

function Page() {
  const { path, q } = route.value;
  const get = (k: string) => q.get(k) ?? "";
  // a link made before the pages shared one name for the project says root
  const proj = get("p") || get("root");
  switch (placeOf(path)) {
    case "/project":
    case "/candidates":
      return <CandidatesView project={proj} />;
    case "/day":
      return <DayView project={proj} date={get("d")} builtin={get("builtin") === "1"} />;
    case "/pick":
      return <PickView id={get("id")} />;
    case "/inbox":
      return <Inbox />;
    case "/agents":
      return <Agents />;
    case "/servers":
      return <ServersView project={proj} />;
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
      return <Inbox />;
  }
}

function TabLink({ tab, here }: { tab: Tab; here: string }) {
  return (
    <a href={tab.path} class={here === tab.path ? "on" : ""}>
      {tab.label}
      {!!tab.badge && <span class="badge">{tab.badge}</span>}
    </a>
  );
}

function Nav() {
  const here = placeOf(route.value.path);
  return (
    <nav class="tabs">
      {tabs().map((t) => (
        <TabLink key={t.path} tab={t} here={here} />
      ))}
    </nav>
  );
}

/** BottomNav is the phone's bar: the pages that fit, and the rest in a panel "More" opens. */
export function BottomNav() {
  const here = placeOf(route.value.path);
  // the panel is open on the page it was opened on, so moving on closes it
  const [openOn, setOpenOn] = useState("");
  const open = openOn === here;
  const setOpen = (to: boolean) => setOpenOn(to ? here : "");
  // forget it on any other page, or coming back would find the panel open
  if (openOn && !open) setOpenOn("");
  const { bar, more } = barOf(tabs());
  return (
    <>
      {open && (
        <nav id="more-pages" class="more" aria-label="More pages" onClick={() => setOpen(false)}>
          {more.map((t) => (
            <TabLink key={t.path} tab={t} here={here} />
          ))}
        </nav>
      )}
      <nav class="tabs">
        {bar.map((t) => (
          <TabLink key={t.path} tab={t} here={here} />
        ))}
        {more.length > 0 && (
          <button
            type="button"
            class={more.some((t) => t.path === here) ? "on" : ""}
            aria-expanded={open}
            aria-controls="more-pages"
            onClick={() => setOpen(!open)}
          >
            More
          </button>
        )}
      </nav>
    </>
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
        <BottomNav />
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
  // a link that signs in and names a project is the dashboard command's: the tab is that project's
  const [code] = useState(() => {
    const taken = takeCode();
    const named = new URLSearchParams(location.search).get("p");
    if (taken && named) bind(named);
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
