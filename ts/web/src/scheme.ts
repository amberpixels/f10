import { signal } from "@preact/signals";

export type Scheme = "light" | "dark";

/** The colour set in use, which the root's data-theme names. */
export const scheme = signal<Scheme>("light");

/**
 * followScheme puts the system's light or dark setting on el, and keeps it
 * there as the setting changes. It returns what stops it. It is the one
 * reader of the setting, so a skin with a choice of its own has one place to go.
 */
export function followScheme(el: HTMLElement = document.documentElement): () => void {
  const system = typeof matchMedia === "function" ? matchMedia("(prefers-color-scheme: dark)") : null;
  const apply = () => {
    const now = system?.matches ? "dark" : "light";
    // the attribute first: whoever reads the signal may read the colours drawn
    el.dataset.theme = now;
    scheme.value = now;
  };
  apply();
  system?.addEventListener?.("change", apply);
  return () => system?.removeEventListener?.("change", apply);
}
