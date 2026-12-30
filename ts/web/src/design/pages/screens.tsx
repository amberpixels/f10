import { useEffect } from "preact/hooks";

import { Shell } from "../../app";
import { caller } from "../../session";
import { panel, type Panel } from "../../shell/panels";
import { SignIn } from "../../shell/SignIn";
import * as s from "../samples";
import type { Mood } from "../daemon";
import type { Page, Sample } from "../types";

const at = (path: string, q: Record<string, string> = {}) => `${path}?${new URLSearchParams({ p: s.P, ...q })}`;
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

const signIn = (name: string, props: Parameters<typeof SignIn>[0]): Sample => ({ name, at: "/", height: 560, draw: () => <SignIn {...props} /> });

export const screens: Page[] = [
  { slug: "now", title: "Now", frames: "one", samples: [...moods(at("/now")), { name: "With working days", mood: "workday", at: at("/now"), height: HEIGHT, draw: Screen }] },
  { slug: "finished", title: "What was finished", frames: "one", samples: [...moods(at("/finished")), { name: "One date, with its saved Day", at: at("/finished", { d: s.pastDay.date }), height: HEIGHT, draw: Screen }] },
  { slug: "candidates", title: "Candidates", frames: "one", samples: moods(at("/candidates")) },
  { slug: "changes", title: "Changes", frames: "one", samples: moods(at("/board"), ["Full", "Loading", "Empty", "Failed"]) },
  { slug: "agents", title: "Agents", frames: "one", samples: moods(at("/agents")) },
  { slug: "inbox", title: "Inbox", frames: "one", samples: moods(at("/inbox")) },
  { slug: "servers", title: "Servers", frames: "one", samples: [...moods(at("/servers")), { name: "A log open", at: at("/servers", { t: "HB-221", s: "web" }), height: HEIGHT, draw: Screen }] },
  { slug: "settings", title: "Settings", frames: "one", samples: moods(at("/settings"), ["Full", "Loading", "Failed"]) },
  { slug: "task", title: "A task", frames: "one", samples: moods(at("/task", { t: "HB-221" })) },
  { slug: "file", title: "A file", frames: "one", samples: moods(at("/artifact", { t: "HB-221", k: "plan", n: "HB-221.md" }), ["Full", "Loading", "Failed"]) },
  { slug: "explains", title: "Explains", frames: "one", samples: moods(at("/explains")) },
  { slug: "explain", title: "An explain", frames: "one", samples: moods(at("/explain", { n: "HB-221" }), ["Full", "Loading", "Failed"]) },
  { slug: "audits", title: "Audits", frames: "one", samples: moods(at("/audits")) },
  { slug: "audit", title: "An audit", frames: "one", samples: moods(at("/audit", { n: "autumn" }), ["Full", "Loading", "Failed"]) },
  { slug: "standup", title: "Standup", frames: "one", samples: moods(at("/pick")) },
  { slug: "new-task", title: "New task", frames: "one", samples: [{ name: "Open", at: at("/now"), height: HEIGHT, draw: opened("new") }] },
  { slug: "start-tasks", title: "Start tasks", frames: "one", samples: [{ name: "Open", at: at("/now"), height: HEIGHT, draw: opened("start") }] },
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
