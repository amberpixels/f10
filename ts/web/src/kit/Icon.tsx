import "./icon.css";

// stroke icons on a 16px grid
const STROKE = {
  check: "M3.5 8.5l3 3 6-7",
  cross: "M4 4l8 8M12 4l-8 8",
  plus: "M8 3v10M3 8h10",
  out: "M5 11l6-6M6 5h5v5",
  down: "M4 6.5l4 4 4-4",
  left: "M9.5 4l-4 4 4 4",
  right: "M6.5 4l4 4-4 4",
  warn: "M8 2.5l6 11H2zM8 6.5v3.2M8 11.6h.01",
  stop: "M4.5 4.5h7v7h-7z",
  idle: "M12.5 8a4.5 4.5 0 1 1-9 0 4.5 4.5 0 0 1 9 0",
  run: "M8 3a5 5 0 1 1-4.6 3",
  search: "M11 7a4 4 0 1 1-8 0 4 4 0 0 1 8 0M10 10l3.5 3.5",
  copy: "M6 6h7v7H6zM10 3H3v7",
  more: "M3.5 8h.01M8 8h.01M12.5 8h.01",
  calendar: "M2.5 4h11v9.5h-11zM2.5 7h11M5.5 2v3M10.5 2v3",
  file: "M4 2h5l3 3v9H4zM9 2v3h3",
  home: "M2.5 7.5L8 2.5l5.5 5M4 6.5v7h8v-7",
  tasks: "M2.5 4l1 1 2-2M2.5 11l1 1 2-2M8 4.5h5.5M8 11.5h5.5",
  agent: "M3 5.5h10V13H3zM8 5.5V3M6 9v.5M10 9v.5",
  app: "M2 3h12v10H2zM2 6h12M4 4.5h.01M6 4.5h.01",
  settings: "M10.2 8a2.2 2.2 0 1 1-4.4 0 2.2 2.2 0 0 1 4.4 0M8 2v1.8M8 12.2V14M2 8h1.8M12.2 8H14M3.8 3.8L5 5M11 11l1.2 1.2M12.2 3.8L11 5M5 11l-1.2 1.2",
  bell: "M4 11V7a4 4 0 0 1 8 0v4l1 1H3zM7 14h2",
  person: "M10.5 5.5a2.5 2.5 0 1 1-5 0 2.5 2.5 0 0 1 5 0M3 13.5c.5-3 2.5-4 5-4s4.5 1 5 4",
  server: "M2 3.5h12v9H2zM2 6.5h12",
  // a branch that joins another, and one that went into something
  merge: "M4.5 5.5a1.5 1.5 0 1 1 .01 0v5M4.5 13.5a1.5 1.5 0 1 1 .01 0M4.5 5.5c0 3 2.5 3.5 5.5 3.5M11.5 10.5a1.5 1.5 0 1 1 .01 0",
  held: "M8.5 3h4.5v10H8.5M2.5 8h6.5M6.5 5.5L9 8l-2.5 2.5",
  notion: "M2.5 2.5h11v11h-11zM5.8 11V5l4.4 6V5",
  linear: "M14 8A6 6 0 1 1 2 8a6 6 0 0 1 12 0M2.5 6.2l7.3 7.3M4.4 3.6l8 8M7.4 2.2l6.4 6.4",
};

const FILL = {
  github:
    "M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82.64-.18 1.32-.27 2-.27s1.36.09 2 .27c1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.01 8.01 0 0 0 16 8c0-4.42-3.58-8-8-8z",
  gitlab:
    "M8 14.6L.9 9.3a1 1 0 0 1-.36-1.1L2.9 1.3a.4.4 0 0 1 .76 0l1.5 4.6h5.7l1.5-4.6a.4.4 0 0 1 .76 0l2.34 6.9a1 1 0 0 1-.36 1.1z",
};

export type IconName = keyof typeof STROKE | keyof typeof FILL;

export const iconNames = [...Object.keys(STROKE), ...Object.keys(FILL)] as IconName[];

type Look = { name: IconName; size?: number; class?: string };

function attributes({ name, size = 15, class: cls }: Look) {
  const fill = name in FILL;
  return {
    class: cls ? `f-icon ${cls}` : "f-icon",
    width: size,
    height: size,
    viewBox: "0 0 16 16",
    "aria-hidden": "true" as const,
    fill: fill ? "currentColor" : "none",
    stroke: fill ? "none" : "currentColor",
    "stroke-width": name === "more" ? 2.4 : 1.6,
    "stroke-linecap": "round" as const,
    "stroke-linejoin": "round" as const,
  };
}

const pathOf = (name: IconName) => (name in FILL ? FILL[name as keyof typeof FILL] : STROKE[name as keyof typeof STROKE]);

/** Icon is drawn in the colour of the text and hidden from a screen reader, so a word or a label always goes with it. */
export function Icon(look: Look) {
  return (
    <svg {...attributes(look)}>
      <path d={pathOf(look.name)} />
    </svg>
  );
}

/** iconHTML is an Icon as markup, for a text that is set as HTML. */
export function iconHTML(look: Look): string {
  const all = Object.entries(attributes(look)).map(([k, v]) => `${k}="${v}"`);
  return `<svg ${all.join(" ")}><path d="${pathOf(look.name)}"></path></svg>`;
}
