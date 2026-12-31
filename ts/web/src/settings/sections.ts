import type { SettingEntry } from "../../../gen/f10/v1/projects_pb";
import { hasEditor } from "./editor";

/** A Section is a part of the page. Which settings are in it comes with each setting. */
export type Section = { slug: string; group: string; person: boolean; lead: string };

export const ADVANCED = "advanced";

/** The sections in the order they are listed. */
const KNOWN: Section[] = [
  { slug: "about", group: "About", person: false, lead: "What others get to read about how this project is worked on." },
  { slug: "tasks", group: "Tasks", person: false, lead: "Where tasks live, and what f10 does with them there." },
  { slug: "flow", group: "Flow", person: false, lead: "The steps a task runs through, in order." },
  { slug: "speed", group: "Speed", person: false, lead: "How thorough a run is. It changes the steps of whichever flow runs." },
  { slug: "review", group: "Review and merge", person: false, lead: "From an open pull request to the main branch." },
  { slug: "agents", group: "Agents", person: false, lead: "How agents work here." },
  { slug: "away", group: "While you are away", person: false, lead: "What f10 does on its own with tasks nobody is running." },
  { slug: "days", group: "Working days", person: false, lead: "For a project with working hours. Now then has a date, and putting a task off means the next working day." },
  { slug: "servers", group: "Servers", person: false, lead: "What the project runs while a task is worked on." },
  { slug: ADVANCED, group: "Advanced", person: false, lead: "You can leave these as they are." },
  { slug: "notifications", group: "Notifications", person: true, lead: "How f10 reaches you, in every project." },
  { slug: "defaults", group: "Your defaults", person: true, lead: "What each of your projects starts from. A project can change any of them." },
  { slug: "devices", group: "Other devices", person: true, lead: "Your phone, or another computer." },
];

const slugOf = (group: string) => group.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "");

/** sectionOf is where an entry is drawn. One with no control and no form of its own waits under Advanced, whatever its subject. */
export function sectionOf(e: SettingEntry): Section {
  const group = e.noControl && !hasEditor(e) ? "Advanced" : e.group;
  return (
    KNOWN.find((s) => s.group === group && (s.slug === ADVANCED || s.person === e.person)) ?? {
      slug: `${e.person ? "your-" : ""}${slugOf(group) || "other"}`, group: group || "Other", person: e.person, lead: "",
    }
  );
}

/** sectionsOf is each section with something in it. One the page has no words for comes last in its part. */
export function sectionsOf(entries: SettingEntry[]): Section[] {
  const found = new Map(entries.map((e) => [sectionOf(e).slug, sectionOf(e)]));
  const known = KNOWN.filter((s) => found.delete(s.slug) || s.slug === ADVANCED);
  const all = [...known, ...found.values()];
  return [...all.filter((s) => !s.person), ...all.filter((s) => s.person)];
}
