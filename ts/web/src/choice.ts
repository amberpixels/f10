import { signal } from "@preact/signals";

import type { Option } from "./kit/options";
import { browser, store, stored } from "./store";

/** choice is one way to draw a page, kept in the browser for every project. The first option is the default. */
export function choice(key: string, options: Option[]) {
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
