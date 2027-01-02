import { createContext } from "preact";
import { useContext } from "preact/hooks";

import { rename } from "../router";
import { useUnsent } from "../unsent";
import { usePanelHeld } from "./panels";

/** A Surface is where a document or a task is drawn: a page, or the panel over one. */
export type Surface = {
  /** It is the panel. */
  over: boolean;
  /** It is seen. The panel keeps what was opened before, out of sight. */
  shown: boolean;
  /** The thing's own key in the panel. */
  inside: string;
  /** Tells the panel its title, which a page draws itself. */
  title: (text: string) => void;
  /** Puts another address on the thing, with no entry in the history. */
  rename: (to: string) => void;
};

const PAGE: Surface = { over: false, shown: true, inside: "", title: () => {}, rename };

export const SurfaceContext = createContext<Surface>(PAGE);

export const useSurface = () => useContext(SurfaceContext);

/** useTyped says the part holds text that was not sent, to the page or to the panel it is in. */
export function useTyped(on: boolean) {
  const { over, inside } = useSurface();
  // where a thing is drawn never changes while it is up
  if (over) usePanelHeld(on ? "text" : "", inside);
  else useUnsent(on);
}

/** afterClosed runs once what was open has closed, or a touch screen would close what run opens too. */
export const afterClosed = (run: () => void) => void requestAnimationFrame(() => requestAnimationFrame(run));
