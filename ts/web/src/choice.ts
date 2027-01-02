import { computed, signal } from "@preact/signals";

import type { Option } from "./kit/options";
import { browser, store, stored } from "./store";

/** choice is one way to draw a page, kept in the browser for every project. The first option is the default. */
export function choice(key: string, options: Option[]) {
  const kept = stored(browser, key);
  /** picked is what somebody chose, "" for nobody yet. */
  const picked = signal(options.some((o) => o.value === kept) ? kept : "");
  return {
    options,
    picked,
    now: computed(() => picked.value || options[0].value),
    /** set keeps a choice, and "" gives it back to the default. */
    set(value: string) {
      picked.value = value;
      store(browser, key, value);
    },
  };
}
