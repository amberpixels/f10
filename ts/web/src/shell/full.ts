import { signal } from "@preact/signals";
import { useEffect, useState } from "preact/hooks";

/** full hides the frame's bars on a phone, for a panel that takes the whole screen there. */
export const full = signal(false);

/** useFull asks for the whole screen while on, and gives it back when the page goes. */
export function useFull(on: boolean) {
  useEffect(() => {
    full.value = on;
    return () => {
      full.value = false;
    };
  }, [on]);
}

/** useMedia says whether a media query holds, and draws again when that changes. */
export function useMedia(query: string): boolean {
  const list = () => (typeof matchMedia === "function" ? matchMedia(query) : null);
  const [on, setOn] = useState(() => !!list()?.matches);
  useEffect(() => {
    const l = list();
    const changed = () => setOn(!!l?.matches);
    changed();
    l?.addEventListener?.("change", changed);
    return () => l?.removeEventListener?.("change", changed);
  }, [query]);
  return on;
}

/** onPhone says the page is as narrow as the stylesheets call a phone. */
export const onPhone = () => typeof matchMedia === "function" && matchMedia("(max-width: 600px)").matches;
