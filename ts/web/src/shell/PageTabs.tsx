import { logo } from "../custom/theme";
import { Count } from "../kit/Count";
import { Icon } from "../kit/Icon";
import { nameOf, project } from "../store";
import { Brand } from "./Brand";
import { countOf } from "./counts";
import { LiveState } from "./LiveState";
import { landing, pageHref, placeNow, type Tab, tabOf, tabs } from "./pages";
import "./pagetabs.css";
import { canOpen, openPanel } from "./panels";
import { ProjectSwitcher } from "./ProjectSwitcher";
import "../kit/button.css";

/** TabLink is one page of the project, with its number. */
export function TabLink({ tab, bare }: { tab: Tab; bare?: boolean }) {
  const count = bare ? undefined : countOf(tab.page);
  return (
    <a href={pageHref(tab.page)} aria-current={tabOf(placeNow()) === tab.page ? "page" : undefined}>
      {tab.label}
      {count && <Count {...count} />}
    </a>
  );
}

/** PageTabs is the band over every page. On a phone it keeps the project and New task, and TabBar has the pages. */
export function PageTabs() {
  return (
    <header class="f-frame f-pages">
      <a href={pageHref(landing().page)} class="home" aria-label="f10, home">
        {logo.value ? <img src={logo.value} alt={nameOf(project.value)} /> : <Brand />}
      </a>
      <ProjectSwitcher />
      <nav aria-label="Pages">
        {tabs().map((t) => (
          <TabLink key={t.page} tab={t} />
        ))}
      </nav>
      <div class="end">
        <LiveState />
        {canOpen("new") && (
          <button type="button" class="f-btn new" onClick={() => openPanel("new")}>
            <Icon name="plus" />
            New task
          </button>
        )}
      </div>
    </header>
  );
}
