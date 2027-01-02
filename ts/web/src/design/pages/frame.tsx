import { useEffect } from "preact/hooks";

import { AllKeys } from "../../shell/AllKeys";
import { useCounts } from "../../shell/counts";
import { useShortcuts } from "../../shell/keys";
import { PanelHost } from "../../shell/PanelHost";
import { ProjectSwitcher } from "../../shell/ProjectSwitcher";
import { Sidebar } from "../../shell/Sidebar";
import { TabBar } from "../../shell/TabBar";
import { TaskFinder } from "../../shell/TaskFinder";
import { TopBar } from "../../shell/TopBar";
import { live, projects, start } from "../../store";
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

export function TopBarUse() {
  return <TopBar />;
}
export function SidebarUse() {
  return <Sidebar />;
}
export function ProjectSwitcherUse() {
  return <ProjectSwitcher />;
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

/** NotLive is the bar while the stream is down. */
function NotLive() {
  useEffect(() => {
    // over what the sample daemon says, which comes first
    const t = setTimeout(() => (live.value = "down"), 50);
    return () => clearTimeout(t);
  }, []);
  return <TopBar />;
}

/** Opened is the bar with the person's menu open. */
function Opened() {
  useEffect(() => document.querySelector<HTMLElement>(".f-top .person")?.click(), []);
  return <TopBar />;
}

/** beside is the sidebar with a page next to it. */
const beside = (draw = () => <Sidebar />) => () => (
  <Band>
    <div class="f-cols">
      {draw()}
      <div class="f-sheet" />
    </div>
  </Band>
);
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
      <header class="f-frame f-top">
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
    slug: "top-bar",
    title: "TopBar",
    text: "TopBar",
    file: "shell/TopBar.tsx",
    use: { TopBarUse },
    sheets: ["shell/topbar.css", "shell/personmenu.css", "shell/brand.css", "shell/shell.css", "kit/count.css"],
    frames: "all",
    samples: [
      { name: "A question waits", draw: inBand(TopBar), at: at("home"), height: 120 },
      { name: "On Notifications", draw: inBand(TopBar), at: at("notifications"), height: 120 },
      { name: "Not live", draw: inBand(NotLive), at: at("home"), height: 120 },
      { name: "The person's menu", draw: inBand(Opened), at: at("home"), height: 340 },
      { name: "Nothing waits", draw: inBand(TopBar), at: at("home"), mood: "empty", height: 120 },
      { name: "Read-only", draw: inBand(TopBar), at: at("agents"), mood: "read-only", height: 120 },
    ],
  },
  {
    slug: "sidebar",
    title: "Sidebar",
    text: "Sidebar",
    file: "shell/Sidebar.tsx",
    use: { SidebarUse },
    sheets: ["shell/sidebar.css", "shell/shell.css", "kit/count.css"],
    frames: "all",
    samples: [
      { name: "On Home", draw: beside(), at: at("home"), width: 1280, height: 420 },
      { name: "Another row hovered", draw: beside(() => <As state="hover" of="a:nth-of-type(2)"><Sidebar /></As>), at: at("home"), width: 1280, height: 420 },
      { name: "On a task's page, which lights none", draw: beside(), at: writeAddress("harbor", { page: "task", task: "HB-221" }), width: 1280, height: 420 },
      { name: "On a project with no apps and no counts", draw: beside(), at: at("tasks"), mood: "empty", width: 1280, height: 420 },
      { name: "In a narrow window", draw: beside(), at: at("agents"), height: 420 },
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
      { name: "A few projects", draw: switcher(s.projects), at: at("home"), height: 340 },
      { name: "Past seven, with a search", draw: switcher(s.manyProjects), at: at("home"), height: 460 },
      { name: "Only this one", draw: switcher(s.projects.slice(0, 1)), at: at("home"), height: 120 },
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
      { name: "On Home", draw: atFoot(TabBar), at: at("home"), height: 520 },
      { name: "On a task's page, which lights none", draw: atFoot(TabBar), at: writeAddress("harbor", { page: "task", task: "HB-221" }), height: 520 },
      { name: "On a page under More", draw: atFoot(TabBar), at: at("agents"), height: 520 },
    ],
  },
];
