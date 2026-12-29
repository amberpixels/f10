import { P } from "../api";
import { logo } from "../custom/theme";
import { projectLabel } from "../format";
import { Count } from "../kit/Count";
import { Icon } from "../kit/Icon";
import { route } from "../router";
import { caller, can } from "../session";
import { project } from "../store";
import { Brand } from "./Brand";
import { countOf } from "./counts";
import { LiveState } from "./LiveState";
import { landing, pageHref, type Tab, tabOf, tabs } from "./pages";
import "./pagetabs.css";
import { ProjectSwitcher } from "./ProjectSwitcher";
import "../kit/button.css";

/** TabLink is one page of the project, with its number. */
export function TabLink({ tab, bare }: { tab: Tab; bare?: boolean }) {
  const count = bare ? undefined : countOf(tab.path);
  return (
    <a href={pageHref(tab.path)} aria-current={tabOf(route.value.path) === tab.path ? "page" : undefined}>
      {tab.label}
      {count && <Count {...count} />}
    </a>
  );
}

/** PageTabs is the band over every page. On a phone it keeps the project and New task, and TabBar has the pages. */
export function PageTabs() {
  return (
    <header class="f-frame f-pages">
      <a href={pageHref(landing())} class="home" aria-label="f10, home">
        {logo.value ? <img src={logo.value} alt={projectLabel(project.value)} /> : <Brand />}
      </a>
      <ProjectSwitcher />
      <nav aria-label="Pages">
        {tabs().map((t) => (
          <TabLink key={t.path} tab={t} />
        ))}
      </nav>
      <div class="end">
        <LiveState />
        {can(caller.value, P.createTask) && (
          <a href={pageHref("/capture")} class="f-btn new">
            <Icon name="plus" />
            New task
          </a>
        )}
      </div>
    </header>
  );
}
