import type { SettingEntry } from "../../../gen/f10/v1/projects_pb";

/** What a map's keys hold that the page has a form for. */
const FORMS = ["flow", "agent", "service"];

/** hasEditor says the page changes the setting in a form of its own. */
export const hasEditor = (e: SettingEntry) => e.kind?.name === "map" && FORMS.includes(e.kind.each?.name ?? "");
