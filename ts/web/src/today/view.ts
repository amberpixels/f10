import { choice } from "../choice";

export const timelineView = choice("f10.today.timeline", [
  { value: "line", label: "Line", hint: "The order, one by one" },
  { value: "blocks", label: "Blocks", hint: "What can go together, and how big it is" },
]);

export const listView = choice("f10.today.list", [
  { value: "move", label: "By whose move", hint: "Yours first, then agents" },
  { value: "order", label: "Merge order", hint: "The same order as the timeline" },
]);
