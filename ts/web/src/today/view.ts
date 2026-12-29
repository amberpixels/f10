import { signal } from "@preact/signals";

import type { Option } from "../kit/options";
import { browser, store, stored } from "../store";

/** choice is one way to draw Today, kept in the browser for every project. The first option is the default. */
function choice(key: string, options: Option[]) {
  const kept = stored(browser, key);
  const now = signal(options.some((o) => o.value === kept) ? kept : options[0].value);
  return {
    options,
    now,
    set(value: string) {
      now.value = value;
      store(browser, key, value);
    },
  };
}

export const timelineView = choice("f10.today.timeline", [
  { value: "line", label: "Line", hint: "The order, one by one" },
  { value: "blocks", label: "Blocks", hint: "What can go together, and how big it is" },
]);

export const listView = choice("f10.today.list", [
  { value: "move", label: "By whose move", hint: "Yours first, then agents" },
  { value: "order", label: "Merge order", hint: "The same order as the timeline" },
]);
