import type { ComponentChildren, ComponentType } from "preact";

import type { Mood } from "./daemon";

/** A Sample is a part in one state, with the props it really takes. */
export type Sample = {
  name: string;
  draw: ComponentType;
  /** For a sample in a frame: how the sample daemon answers, the app's address it opens at, and its height. */
  mood?: Mood;
  at?: string;
  height?: number;
  /** The window it needs, for a part whose look goes by it. The frame then scrolls sideways. */
  width?: number;
};

export type Page = {
  /** Its place in the address, under its section's. */
  slug: string;
  title: string;
  /** The folder of its text in docs/design-system/components. */
  text?: string;
  /** What the kit exports that this page shows. */
  kit?: string[];
  /** Where the part is written, from ts/web/src. */
  file?: string;
  /** What the part is called in the code, where the design has another name for it. */
  code?: string;
  /** The component that is drawn first and whose own source is the code shown. */
  use?: Record<string, ComponentType>;
  samples?: Sample[];
  /** The keys it answers and what each does. */
  keys?: [string, string][];
  /** The sheets it is drawn by, from ts/web/src: at least those its file imports. */
  sheets?: string[];
  /** One frame per sample: "all" at once, or "one" with a picker. For parts that fill a screen or read what the whole page shares. */
  frames?: "all" | "one";
  /** It shows on a phone alone. */
  phoneOnly?: boolean;
  /** A page that is no component's draws itself. */
  draw?: ComponentType;
};

export type Section = { slug: string; title: string; pages: Page[] };

export type Children = { children?: ComponentChildren };
