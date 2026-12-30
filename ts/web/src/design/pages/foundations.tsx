import { useLayoutEffect, useRef, useState } from "preact/hooks";

import { contrast } from "../../custom/contrast";
import { Icon, iconNames } from "../../kit/Icon";
import { PAIRS } from "../../kit/pairs";
import { Table } from "../../kit/Table";
import { scheme } from "../../scheme";
import { ExternalLink, PrLink, TaskLink, TrackerLink } from "../../task/links";
import { Named, Row } from "../pinned";
import * as s from "../samples";
import { colours, families, radii, shadows, spaces, type Style, styles, type Token } from "../tokens";
import type { Page } from "../types";

const THEMES = ["light", "dark"] as const;

/** held is what a colour measures on each ground it is drawn on, or as a ground under each colour. */
function held(token: string, value: (t: string) => string) {
  return PAIRS.flatMap((p) => {
    const on = p.colours.includes(token) ? p.grounds.map((g) => [token, g, `on ${g}`]) : p.grounds.includes(token) && p.grounds.length === 1 ? p.colours.map((c) => [c, token, `under ${c}`]) : [];
    return on.map(([c, g, word]) => ({ word, ratio: contrast(value(c), value(g)), least: p.least }));
  });
}

/** Swatch is a token in one theme: the colour, its value as the sheet gives it, and its contrast. */
function Swatch({ token, theme }: { token: string; theme: (typeof THEMES)[number] }) {
  const at = useRef<HTMLDivElement>(null);
  const [value, setValue] = useState<Record<string, string>>({});
  useLayoutEffect(() => {
    const sheet = getComputedStyle(at.current!);
    setValue(Object.fromEntries(colours.map((t) => [t.name, sheet.getPropertyValue(`--${t.name}`).trim()])));
  }, []);
  return (
    <div ref={at} class="d-swatch" data-theme={theme}>
      <span class="chip" style={{ background: `var(--${token})` }} />
      <code>{value[token]}</code>
      {held(token, (t) => value[t] ?? "").map(({ word, ratio, least }) => (
        <small key={word} class={ratio && ratio < least ? "f-bad" : "f-muted"}>
          {ratio ? `${ratio.toFixed(1)} ${word}` : ""}
          {ratio && ratio < least ? `, under ${least}` : ""}
        </small>
      ))}
    </div>
  );
}

function Name({ token }: { token: Token }) {
  return (
    <div class="d-token" id={`token-${token.name}`} tabIndex={-1}>
      <code>{token.name}</code>
      <span class="f-muted">{token.role}</span>
    </div>
  );
}

function Colour() {
  return (
    <>
      <p>Each value is read from the sheet, and its contrast is measured from it. Words hold 4.5, and edges and the focus ring hold 3.</p>
      <ul class="d-list">
        {colours.map((t) => (
          <li key={t.name}>
            <Name token={t} />
            {THEMES.map((theme) => (
              <Swatch key={theme} token={t.name} theme={theme} />
            ))}
          </li>
        ))}
      </ul>
    </>
  );
}

/** Measured is a text in its style, with the size, the line and the weight the browser gives it. */
function Measured({ style }: { style: Style }) {
  const at = useRef<HTMLParagraphElement>(null);
  const [said, say] = useState("");
  useLayoutEffect(() => {
    const c = getComputedStyle(at.current!);
    say([`${c.fontSize} on ${c.lineHeight}`, `weight ${c.fontWeight}`].join(", "));
  }, []);
  return (
    <div>
      <p ref={at} style={{ font: `var(--text-${style.name})` }}>
        {style.sample}
      </p>
      <small class="f-muted">{said}</small>
    </div>
  );
}

function Type() {
  return (
    <>
      <ul class="d-list two">
        {families.map((f) => (
          <li key={f.name}>
            <Name token={f} />
            <p style={{ fontFamily: `var(--${f.name})` }}>Aa Bb Cc 0123456789 Il1 O0</p>
          </li>
        ))}
      </ul>
      {styles.map((g) => (
        <section key={g.name} class="d-part">
          <h2>{g.name}</h2>
          <ul class="d-list two">
            {g.styles.map((t) => (
              <li key={t.name}>
                <Name token={{ ...t, name: `text-${t.name}` }} />
                <Measured style={t} />
              </li>
            ))}
          </ul>
        </section>
      ))}
    </>
  );
}

/** Value is a property as the sheet gives it in the theme that is up. */
function Value({ token }: { token: string }) {
  const at = useRef<HTMLElement>(null);
  const [value, setValue] = useState("");
  const theme = scheme.value;
  useLayoutEffect(() => setValue(getComputedStyle(at.current!).getPropertyValue(`--${token}`).trim()), [theme]);
  return <code ref={at}>{value}</code>;
}

const measures = (tokens: Token[], draw: (name: string) => preact.ComponentChildren) => (
  <ul class="d-list two">
    {tokens.map((t) => (
      <li key={t.name}>
        <Name token={t} />
        <div class="d-measure">
          {draw(t.name)}
          <Value token={t.name} />
        </div>
      </li>
    ))}
  </ul>
);

const Spacing = () => measures(spaces, (t) => <span class="bar" style={{ width: `var(--${t})` }} />);

const Shape = () => (
  <>
    {measures(radii, (t) => (
      <span class="box" style={{ borderRadius: `var(--${t})` }} />
    ))}
    <section class="d-part">
      <h2>Shadow</h2>
      {measures(shadows, (t) => (
        <span class="box" style={{ boxShadow: `var(--${t})` }} />
      ))}
    </section>
  </>
);

export function IconUse() {
  return <Icon name="check" size={16} />;
}

const icons = (names: readonly (typeof iconNames)[number][]) => () => (
  <Row>
    {names.map((n) => (
      <Named key={n} name={n}>
        <Icon name={n} size={20} />
      </Named>
    ))}
  </Row>
);
const MARKS: readonly string[] = ["github", "gitlab", "notion", "linear"];

const Links = () => (
  <Table
    label="Links"
    columns={[
      { key: "link", label: "Looks like" },
      { key: "opens", label: "Opens" },
    ]}
    rows={[
      { link: <TaskLink task={s.items[0].task!} project={s.P} />, opens: "The task, in this tab" },
      { link: <TrackerLink task={s.items[0].task!} />, opens: "The task in its tracker, in a new tab" },
      { link: <PrLink pr={s.items[0].pr!} />, opens: "The request, in a new tab" },
      { link: <ExternalLink href="http://localhost:3221" icon="server" name="localhost:3221" />, opens: "A running app, in a new tab" },
      { link: <a href="/day">Today</a>, opens: "Another page or file of f10, in this tab" },
    ]}
  />
);

export const foundations: Page[] = [
  { slug: "colour", title: "Colour", draw: Colour },
  { slug: "type", title: "Type", draw: Type },
  { slug: "spacing", title: "Spacing", draw: Spacing },
  { slug: "shape", title: "Shape and shadow", draw: Shape },
  {
    slug: "icons",
    title: "Icons and marks",
    text: "Icon",
    kit: ["Icon"],
    file: "kit/Icon.tsx",
    use: { IconUse },
    sheets: ["kit/icon.css"],
    samples: [
      { name: "Icons", draw: icons(iconNames.filter((n) => !MARKS.includes(n))) },
      { name: "Marks", draw: icons(iconNames.filter((n) => MARKS.includes(n))) },
      { name: "Running", draw: () => <Icon name="run" size={20} class="f-spin" /> },
    ],
  },
  { slug: "links", title: "Links", draw: Links },
];
