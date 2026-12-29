import { signal } from "@preact/signals";
import { useEffect } from "preact/hooks";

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

/** onPhone says the page is as narrow as the stylesheets call a phone. */
export const onPhone = () => typeof matchMedia === "function" && matchMedia("(max-width: 600px)").matches;
