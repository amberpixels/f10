import { useEffect, useRef, useState } from "preact/hooks";

import { RecordKind } from "../../gen/f10/v1/records_pb";
import { message, refusedForGood, unauthenticated } from "./api";
import { Theme } from "./custom/theme";
import { EmptyState } from "./kit/EmptyState";
import { Button } from "./kit/Button";
import { Notice } from "./kit/Notice";
import { Skeleton } from "./kit/Skeleton";
import { readAddress, writeAddress } from "./places";
import { fragment, onLink, rename, route } from "./router";
import { caller, keepToken, takeCode, token } from "./session";
import { AllKeys } from "./shell/AllKeys";
import { useCounts } from "./shell/counts";
import { full } from "./shell/full";
import { useShortcuts } from "./shell/keys";
import { Leaving } from "./shell/Leaving";
import { landing, pageHref, placeNow } from "./shell/pages";
import { PanelHost } from "./shell/PanelHost";
import { usePanelAddress } from "./shell/panels";
import "./shell/shell.css";
import { Sidebar } from "./shell/Sidebar";
import { SignIn } from "./shell/SignIn";
import { TabBar } from "./shell/TabBar";
import { TaskFinder } from "./shell/TaskFinder";
import { TopBar } from "./shell/TopBar";
import { TypedProject } from "./shell/TypedProject";
import { address, api, bind, checking, hasServers, hrefTo, opening, project, projectAt, projects, projectsRead, serversOf, settle, start } from "./store";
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
  const { place, name, ref, q } = address.value;
  const now = placeNow();
  const get = (k: string) => q.get(k) ?? "";
  const proj = project.value;
  // a pick names its own projects
  if (now.page === "pick") return <PickView id={now.id} />;
  if ((name || ref || !proj) && opening.value.is !== "open") return <Opening />;
  // the asks and agents of no listed project show in every tab
  if (!proj && now.page !== "notifications" && now.page !== "agents") return <NoProject />;
  // an address that names no page is on its way to the landing page's own
  if (place.page === "panel") return <NowView project={proj} />;
  switch (now.page) {
    case "tasks":
      return <CandidatesView project={proj} />;
    case "home":
      return <NowView project={proj} builtin={get("builtin") === "1"} />;
    case "finished":
      return <FinishedView key={`${now.date} ${get("until")}`} project={proj} date={now.date ?? ""} until={get("until")} builtin={get("builtin") === "1"} />;
    case "agents":
      return <Agents />;
    case "apps":
      return <ServersView project={proj} />;
    case "settings":
      return <SettingsView project={proj} section={now.section} />;
    case "changes":
      return <Board project={proj} />;
    case "explains":
      return <RecordsView project={proj} kind={RecordKind.EXPLAIN} query={get("q")} />;
    case "audits":
      return <RecordsView project={proj} kind={RecordKind.AUDIT} query={get("q")} />;
    case "explain":
      return <ExplainView project={proj} name={now.name} />;
    case "run":
      return <ExplainView project={proj} name="" run={now.run} />;
    case "audit":
      return <AuditView project={proj} name={now.name} />;
    case "task":
      return <TaskView root={proj} task={now.task} />;
    case "demo":
      return <DemoView root={proj} task={now.task} />;
    case "file":
      return <ArtifactView root={proj} task={now.task} kind={now.kind} name={now.name} />;
    default:
      return <Inbox />;
  }
}

/** Opening stands in for the page while its project is not known: what is being asked, or what the person has to say. */
function Opening() {
  const at = opening.value;
  const { place, q } = address.value;
  switch (at.is) {
    case "which":
      return (
        <EmptyState title={`Which ${at.name}?`}>
          <p>Several projects go by this name.</p>
          <ul>
            {at.choices.map((p) => (
              <li key={p.checkout}>
                <a data-opens="page" href={writeAddress(p.slug, place, q)}>{p.slug}</a> <small>{p.checkout}</small>
              </li>
            ))}
          </ul>
        </EmptyState>
      );
    case "unknown":
      return (
        <EmptyState title={`No project is called ${at.name}`} action={projects.value.length === 0 && <TypedProject />}>
          <p>{projects.value.length > 0 ? "Pick one at the top, or run f10 web in the project." : "Run f10 web in the project, or open one here."}</p>
        </EmptyState>
      );
    case "failed":
      return (
        <Notice tone="bad" action={<Button onClick={() => void settle()}>Try again</Button>}>
          The project was not opened: {at.error}
        </Notice>
      );
    default:
      return <Skeleton of="rows" />;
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

/**
 * useAddress puts the address the page has now in place of an old one, one
 * that names no page, and one with a name the project no longer has. So Back,
 * a bookmark and a notification find the page by one address.
 */
function useAddress() {
  const { place, name, q } = address.value;
  const at = placeNow();
  const proj = project.value;
  const { is } = opening.value;
  const pick = place.page === "pick";
  const wait = checking.value;
  // a token that gets no names keeps the one it typed
  const to = name && !projectAt(proj)?.slug ? undefined : hrefTo(proj, at, q);
  useEffect(() => {
    // peeked, because start may ask, and the answer move the tab, after this was drawn
    if (!to || checking.peek() || project.peek() !== proj || place.page === "panel" || (!pick && (!proj || is !== "open"))) return;
    // the address as it is now: a page opened since this was drawn must not be taken back
    const now = route.peek();
    if (address.peek().place === place && to !== (now.q.size ? `${now.path}?${now.q}` : now.path)) rename(to + fragment());
  }, [place, to, is, wait]);
}

/**
 * useAppsLeft moves a switch on from Apps to the landing page, once the new
 * project turns out to have none. An Apps page opened by hand stays, and
 * says which key the project lacks.
 */
function useAppsLeft() {
  const proj = project.value;
  const place = placeNow().page;
  const before = useRef(proj);
  const [switched, setSwitched] = useState("");
  useEffect(() => {
    if (before.current && before.current !== proj) setSwitched(place === "apps" ? proj : "");
    before.current = proj;
  }, [proj]);
  const none = switched === proj && place === "apps" && !!serversOf() && !hasServers();
  useEffect(() => {
    if (none) rename(pageHref(landing().page));
  }, [none]);
  // the page opened again by hand is no switch
  useEffect(() => {
    if (place !== "apps") setSwitched("");
  }, [place]);
}

export function Shell() {
  useEffect(() => start(), []);
  useAddress();
  usePanelAddress();
  useAppsLeft();
  useCounts();
  useShortcuts();
  return (
    <div class={full.value ? "f-shell full" : "f-shell"} onClick={onLink}>
      <Theme />
      <TopBar />
      <div class="f-cols">
        <Sidebar />
        <div class="f-sheet">
          <Leaving />
          <main class="f-main">
            {/* keyed, so a switch drops the old project's rows, searches and late answers at once */}
            <Page key={project.value} />
          </main>
        </div>
      </div>
      <TabBar />
      <AllKeys />
      <PanelHost />
      <TaskFinder />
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
    const { name, ref } = readAddress(location.pathname, new URLSearchParams(location.search));
    if (code && (name || ref)) bind();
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
