import type { Ref } from "preact";

import { Icon } from "../kit/Icon";
import { SearchField } from "../kit/SearchField";
import "../kit/tone.css";
import "./settings.css";

export type NavItem = { name: string; href: string; active?: boolean; problem?: boolean };

/** SectionNav is the sections of Settings, the project's and then the person's, with Find over them. */
export function SectionNav(props: { groups: { name: string; items: NavItem[] }[]; find: string; onFind: (text: string) => void; findRef?: Ref<HTMLInputElement> }) {
  return (
    <nav class="f-secnav" aria-label="Settings">
      <SearchField label="Find a setting" value={props.find} onInput={props.onFind} inputRef={props.findRef} />
      {props.groups.map((g) => (
        <div key={g.name}>
          <h2>{g.name}</h2>
          <ul>
            {g.items.map((i) => (
              <li key={i.href}>
                <a href={i.href} aria-current={i.active ? "page" : undefined}>
                  {i.name}
                  {i.problem && (
                    <>
                      <Icon name="cross" size={14} class="f-bad" />
                      <span class="f-sr">, has a problem</span>
                    </>
                  )}
                </a>
              </li>
            ))}
          </ul>
        </div>
      ))}
    </nav>
  );
}
