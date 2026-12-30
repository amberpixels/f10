import { useEffect, useState } from "preact/hooks";

import type { FollowedSource } from "../../../gen/f10/v1/events_pb";
import { ago } from "../format";
import { SidePanel } from "../kit/SidePanel";
import { onLink } from "../router";
import { failing, sources } from "../store";
import { allKeysOpen, keysNow } from "./keys";
import "./keybar.css";

/** readLine says when each source of the project last answered, such as "Host read 1 min ago, tracker just now". */
export function readLine(list: FollowedSource[], now = Date.now()): string {
  const said = list.map((s) => {
    if (failing(s)) return `${s.name} not read`;
    return s.answeredAt ? `${s.name} read ${ago(s.answeredAt, now)}` : "";
  });
  const line = said.filter(Boolean).join(", ");
  return line.charAt(0).toUpperCase() + line.slice(1);
}

/** listed is the shortcuts a person is told of. */
const listed = () => keysNow().filter((k) => !k.unlisted);

const TICK_MS = 30_000;

/** KeyBar is the foot of every page: its shortcuts, each a button too, and when each source last answered. */
export function KeyBar() {
  const [now, setNow] = useState(Date.now());
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), TICK_MS);
    return () => clearInterval(t);
  }, []);
  // an answer newer than the last tick is just now, never ahead of the clock
  const line = readLine(sources.value, Math.max(now, Date.now()));
  return (
    <footer class="f-frame f-keys">
      {listed().map((k) => (
        <button key={k.key} type="button" onClick={k.run}>
          <kbd>{k.shown ?? k.key}</kbd>
          {k.label}
        </button>
      ))}
      {line && <span class="end">{line}</span>}
    </footer>
  );
}

/** AllKeys lists the shortcuts of the page that is up. */
export function AllKeys() {
  return (
    <SidePanel title="All keys" open={allKeysOpen.value} onClose={() => (allKeysOpen.value = false)}>
      <ul class="f-allkeys">
        {[...listed().filter((k) => k.key !== "?"), { key: "Esc", shown: "Esc", label: "Close a panel or a list" }].map((k) => (
          <li key={k.key}>
            <kbd>{k.shown ?? k.key}</kbd>
            {k.label}
          </li>
        ))}
      </ul>
      <p class="f-muted">
        Keys work while you are not typing.
        {listed().filter((k) => k.chord).map((k) => ` ${k.shown} works while you type too.`)}
      </p>
      {/* the panel is drawn outside the frame, whose own handler asks before typed text is lost */}
      <p onClick={onLink}>
        <a href="/design">The design of these pages, part by part</a>
      </p>
    </SidePanel>
  );
}
