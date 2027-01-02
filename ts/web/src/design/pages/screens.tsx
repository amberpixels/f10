import { useEffect } from "preact/hooks";

import { Shell } from "../../app";
import { caller } from "../../session";
import { panel, type Panel } from "../../shell/panels";
import { timelineView } from "../../now/view";
import { SignIn } from "../../shell/SignIn";
import * as s from "../samples";
import type { Mood } from "../daemon";
import { type How, type Place, writeAddress } from "../../places";
import type { Page, Sample } from "../types";

const at = (place: Place, how?: How) => writeAddress("harbor", place, how)!;
const none = () => {};
const HEIGHT = 820;

/** The whole app, and sign-in once a sample's own Sign out was pressed. */
const Screen = () => (caller.value ? <Shell /> : <SignIn local />);

const states: [string, Mood][] = [
  ["Full", "full"],
  ["Loading", "loading"],
  ["Empty", "empty"],
  ["Failed", "failed"],
  ["Read-only", "read-only"],
];

/** moods is a page of the app in each of its states. */
const moods = (to: string, only = states.map(([name]) => name)): Sample[] =>
  states.filter(([name]) => only.includes(name)).map(([name, mood]) => ({ name, mood, at: to, height: HEIGHT, draw: Screen }));

const opened = (which: Panel) => () => {
  useEffect(() => {
    panel.value = which;
  }, []);
  return <Screen />;
};

const withTimeline = () => {
  useEffect(() => {
    timelineView.picked.value = "line";
  }, []);
  return <Screen />;
};

const signIn = (name: string, props: Parameters<typeof SignIn>[0]): Sample => ({ name, at: "/", height: 560, draw: () => <SignIn {...props} /> });

export const screens: Page[] = [
  { slug: "home", title: "Home", frames: "one", samples: [...moods(at({ page: "home" })), { name: "With working days", mood: "workday", at: at({ page: "home" }), height: HEIGHT, draw: Screen }, { name: "A question alone", mood: "question", at: at({ page: "home" }), height: HEIGHT, draw: Screen }, { name: "Nothing needs you", mood: "quiet", at: at({ page: "home" }), height: HEIGHT, draw: Screen }, { name: "With the timeline", at: at({ page: "home" }), height: HEIGHT, draw: withTimeline }] },
  { slug: "finished", title: "What was finished", frames: "one", samples: [...moods(at({ page: "finished" })), { name: "One date, with its saved Day", at: at({ page: "finished", date: s.pastDay.date }), height: HEIGHT, draw: Screen }] },
  { slug: "tasks", title: "Tasks", frames: "one", samples: moods(at({ page: "tasks" })) },
  { slug: "changes", title: "Changes", frames: "one", samples: moods(at({ page: "changes" }), ["Full", "Loading", "Empty", "Failed"]) },
  { slug: "agents", title: "Agents", frames: "one", samples: moods(at({ page: "agents" })) },
  { slug: "notifications", title: "Notifications", frames: "one", samples: moods(at({ page: "notifications" })) },
  { slug: "apps", title: "Apps", frames: "one", samples: [...moods(at({ page: "apps" })), { name: "A log open", at: at({ page: "apps" }, { t: "HB-221", s: "web" }), height: HEIGHT, draw: Screen }] },
  { slug: "settings", title: "Settings", frames: "one", samples: [...moods(at({ page: "settings" }), ["Full", "Loading", "Failed", "Read-only"]), ...["tasks", "flow", "speed", "agents", "away", "days", "servers", "advanced", "devices"].map((section) => ({ name: `Section: ${section}`, at: at({ page: "settings", section }), height: HEIGHT, draw: Screen })), { name: "Find", at: at({ page: "settings" }, { q: "merge" }), height: HEIGHT, draw: Screen }] },
  { slug: "task", title: "A task", frames: "one", samples: moods(at({ page: "task", task: "HB-221" })) },
  { slug: "file", title: "A file", frames: "one", samples: moods(at({ page: "file", task: "HB-221", kind: "plan", name: "HB-221.md" }), ["Full", "Loading", "Failed"]) },
  {
    slug: "over",
    title: "Over a page",
    frames: "one",
    samples: [
      { name: "A plan over its task", at: `${at({ page: "task", task: "HB-221" })}?over=tasks/HB-221/files/plan/HB-221.md`, height: HEIGHT, draw: Screen },
      { name: "A mentioned task", at: `${at({ page: "tasks" })}?over=tasks/HB-221`, height: HEIGHT, draw: Screen },
      { name: "An explain", at: `${at({ page: "artifacts" })}?over=artifacts/explains/HB-221`, height: HEIGHT, draw: Screen },
      { name: "An audit", at: `${at({ page: "artifacts" })}?over=artifacts/audits/autumn`, height: HEIGHT, draw: Screen },
    ],
  },
  {
    slug: "artifacts",
    title: "Artifacts",
    frames: "one",
    samples: [
      ...moods(at({ page: "artifacts" })),
      { name: "One kind", at: at({ page: "artifacts", filter: "explains" }), height: HEIGHT, draw: Screen },
      { name: "A search", at: at({ page: "artifacts" }, { q: "fare" }), height: HEIGHT, draw: Screen },
    ],
  },
  { slug: "explain", title: "An explain", frames: "one", samples: moods(at({ page: "explain", name: "HB-221" }), ["Full", "Loading", "Failed"]) },
  { slug: "audit", title: "An audit", frames: "one", samples: moods(at({ page: "audit", name: "autumn" }), ["Full", "Loading", "Failed"]) },
  { slug: "standup", title: "Standup", frames: "one", samples: moods(at({ page: "pick", id: "p1" })) },
  {
    slug: "opening",
    title: "Opening a project",
    frames: "one",
    samples: [
      { name: "A name that several have", at: "/pier/home", height: 420, draw: Screen },
      { name: "A name nobody has", at: "/quay/home", height: 420, draw: Screen },
    ],
  },
  { slug: "new-task", title: "New task", frames: "one", samples: [{ name: "Open", at: at({ page: "home" }), height: HEIGHT, draw: opened("new") }] },
  { slug: "start-tasks", title: "Start tasks", frames: "one", samples: [{ name: "Open", at: at({ page: "home" }), height: HEIGHT, draw: opened("start") }] },
  {
    slug: "sign-in",
    title: "Sign-in",
    frames: "one",
    samples: [
      signIn("On this machine", { local: true }),
      signIn("On another device", { local: false }),
      signIn("Signing in", { attempt: { link: true, failed: "", busy: true, onRetry: none } }),
      signIn("No answer", { attempt: { link: false, failed: "connection refused", busy: false, onRetry: none } }),
      signIn("The link was spent", { local: true, note: "this link was used already" }),
    ],
  },
];
