import { choice } from "../choice";

export const timelineView = choice("f10.today.timeline", [
  { value: "off", label: "Off", hint: "Only the list" },
  { value: "line", label: "Line", hint: "The order, one by one" },
  { value: "blocks", label: "Blocks", hint: "What can go together, and how big it is" },
]);

/** timelineOf is how the timeline is drawn: as the person chose, else a line where the project's layout names it. */
export const timelineOf = (named: boolean) => timelineView.picked.value || (named ? "line" : "off");

/** setTimeline keeps a choice. Off is no choice where it is off anyway, or it would hide another project's. */
export function setTimeline(value: string, named: boolean) {
  timelineView.set(value === "off" && !named ? "" : value);
}

export const listView = choice("f10.today.list", [
  { value: "move", label: "By whose move", hint: "Yours first, then agents" },
  { value: "order", label: "Merge order", hint: "The order things can merge in" },
]);
