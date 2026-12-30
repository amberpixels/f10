import { useEffect } from "preact/hooks";

import { AllKeys, KeyBar } from "../../shell/KeyBar";
import { useCounts } from "../../shell/counts";
import { useShortcuts } from "../../shell/keys";
import { PageTabs } from "../../shell/PageTabs";
import { PanelHost } from "../../shell/PanelHost";
import { ProjectSwitcher } from "../../shell/ProjectSwitcher";
import { TabBar } from "../../shell/TabBar";
import { TaskFinder } from "../../shell/TaskFinder";
import { projects, start } from "../../store";
import { As } from "../pinned";
import { type Section, writeAddress } from "../../places";
import * as s from "../samples";
import type { Children, Page } from "../types";

/** Band is a part of the frame with the lists it counts read, and the panels its keys open. */
function Band({ children }: Children) {
  useEffect(() => start(), []);
  useCounts();
  useShortcuts();
  return (
    <div class="f-shell">
      {children}
      <AllKeys />
      <PanelHost />
      <TaskFinder />
    </div>
  );
}

export function PageTabsUse() {
  return <PageTabs />;
}
export function ProjectSwitcherUse() {
  return <ProjectSwitcher />;
}
export function KeyBarUse() {
  return <KeyBar />;
}
export function TabBarUse() {
  return <TabBar />;
}

const inBand = (Part: preact.ComponentType) => () => (
  <Band>
    <Part />
  </Band>
);
const Space = () => <div class="d-grow" />;
const at = (page: Section) => writeAddress("harbor", { page })!;

/** Switcher is the project in its band, with as many projects to go to. */
const switcher = (list: typeof s.projects) => () => {
  useEffect(() => {
    // over what the daemon lists, which comes first
    const t = setTimeout(() => (projects.value = list), 50);
    return () => clearTimeout(t);
  }, []);
  return (
    <Band>
      <header class="f-frame f-pages">
        <ProjectSwitcher />
      </header>
    </Band>
  );
};

const atFoot = (Part: preact.ComponentType) => () => (
  <Band>
    <Space />
    <Part />
  </Band>
);

export const frame: Page[] = [
  {
    slug: "page-tabs",
    title: "PageTabs",
    text: "PageTabs",
    file: "shell/PageTabs.tsx",
    use: { PageTabsUse },
    sheets: ["shell/pagetabs.css", "shell/shell.css", "kit/button.css", "kit/count.css"],
    frames: "all",
    samples: [
      { name: "On Now", draw: inBand(PageTabs), at: at("now"), height: 260 },
      { name: "Another tab hovered", draw: inBand(() => <As state="hover" of="nav > a:nth-child(2)"><PageTabs /></As>), at: at("now"), height: 120 },
      { name: "On a task's page, which lights none", draw: inBand(PageTabs), at: writeAddress("harbor", { page: "task", task: "HB-221" }), height: 120 },
      { name: "On a project with no servers and no counts", draw: inBand(PageTabs), at: at("inbox"), mood: "empty", height: 260 },
      { name: "Read-only", draw: inBand(PageTabs), at: at("agents"), mood: "read-only", height: 260 },
    ],
  },
  {
    slug: "project-switcher",
    title: "ProjectSwitcher",
    text: "ProjectSwitcher",
    file: "shell/ProjectSwitcher.tsx",
    use: { ProjectSwitcherUse },
    keys: [
      ["P", "Open it from any page"],
      ["Escape", "Close it"],
    ],
    sheets: ["shell/projectswitcher.css", "task/mover.css", "shell/shell.css"],
    frames: "all",
    samples: [
      { name: "A few projects", draw: switcher(s.projects), at: at("now"), height: 340 },
      { name: "Past seven, with a search", draw: switcher(s.manyProjects), at: at("now"), height: 460 },
      { name: "Only this one", draw: switcher(s.projects.slice(0, 1)), at: at("now"), height: 120 },
    ],
  },
  {
    slug: "key-bar",
    title: "KeyBar",
    text: "KeyBar",
    file: "shell/KeyBar.tsx",
    use: { KeyBarUse },
    keys: [["?", "List every key"]],
    sheets: ["shell/keybar.css", "shell/shell.css"],
    frames: "all",
    samples: [
      { name: "Every key", draw: atFoot(KeyBar), at: at("now"), height: 420 },
      { name: "A source that failed", draw: atFoot(KeyBar), at: at("now"), mood: "failed", height: 120 },
      { name: "Read-only", draw: atFoot(KeyBar), at: at("now"), mood: "read-only", height: 120 },
    ],
  },
  {
    slug: "tab-bar",
    title: "TabBar",
    text: "TabBar",
    file: "shell/TabBar.tsx",
    use: { TabBarUse },
    sheets: ["shell/tabbar.css", "shell/shell.css"],
    frames: "all",
    phoneOnly: true,
    samples: [
      { name: "On Now", draw: atFoot(TabBar), at: at("now"), height: 520 },
      { name: "On a task's page, which lights none", draw: atFoot(TabBar), at: writeAddress("harbor", { page: "task", task: "HB-221" }), height: 520 },
      { name: "On a page under More", draw: atFoot(TabBar), at: at("candidates"), height: 520 },
    ],
  },
];
