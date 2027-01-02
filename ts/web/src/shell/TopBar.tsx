import { P } from "../api";
import { mac } from "../chord";
import { logo } from "../custom/theme";
import { Count } from "../kit/Count";
import { Icon } from "../kit/Icon";
import { Tooltip } from "../kit/Tooltip";
import { caller, can } from "../session";
import { nameOf, project } from "../store";
import { Brand } from "./Brand";
import { asksWaiting } from "./counts";
import { canFind, openFinder } from "./finder";
import { landing, pageHref, placeNow } from "./pages";
import { canOpen, openPanel } from "./panels";
import { liveWord, PersonMenu } from "./PersonMenu";
import { ProjectSwitcher } from "./ProjectSwitcher";
import "./topbar.css";

/** Bell leads to the notifications, with the number of questions that wait for the person. */
function Bell() {
  return (
    <Tooltip text="Notifications" repeatsLabel>
      {(tip) => (
        <a {...tip} class="tool bell" href={pageHref("notifications")} aria-current={placeNow().page === "notifications" ? "page" : undefined}>
          <Icon name="bell" size={18} />
          <span class="f-sr">Notifications </span>
          <Count n={asksWaiting()} label="waiting for your answer" you />
        </a>
      )}
    </Tooltip>
  );
}

/** TopBar is what is global, over every page: the project, finding a task, a new one, the bell and the person. On a phone TabBar has the person's part. */
export function TopBar() {
  const word = liveWord();
  return (
    <header class="f-frame f-top">
      <a href={pageHref(landing().page)} class="home" aria-label="f10, home">
        {logo.value ? <img src={logo.value} alt={nameOf(project.value)} /> : <Brand />}
      </a>
      <ProjectSwitcher />
      {canFind() && (
        <button type="button" class="find" aria-label="Find a task" onClick={openFinder}>
          <Icon name="search" size={18} />
          <span>Find a task</span>
          <kbd>{mac() ? "⌘K" : "Ctrl K"}</kbd>
        </button>
      )}
      <div class="end">
        {/* no live region: every retry would be read out again */}
        {word !== "Live" && <span class="notlive">Not live</span>}
        {canOpen("new") && (
          <button type="button" class="tool new" aria-label="New task" onClick={() => openPanel("new")}>
            <Icon name="plus" size={18} />
            <span>New task</span>
          </button>
        )}
        {can(caller.value, P.listAsks) && <Bell />}
        <PersonMenu />
      </div>
    </header>
  );
}
