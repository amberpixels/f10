import { useRef, useState } from "preact/hooks";

import { Icon } from "../kit/Icon";
import { Popover } from "../kit/Popover";
import { route } from "../router";
import { Session } from "./LiveState";
import { type Tab, tabOf, tabs } from "./pages";
import { TabLink } from "./PageTabs";
import { canOpen, openPanel } from "./panels";
import "./tabbar.css";

/** The pages a phone's bar has room for beside More. */
const BAR = ["/day", "/inbox", "/agents"];

/** TabBar is the pages on a phone: three, and More with the rest and the session. */
export function TabBar() {
  const [open, setOpen] = useState(false);
  const key = useRef<HTMLButtonElement>(null);
  const all = tabs();
  const more: Tab[] = all.filter((t) => !BAR.includes(t.path));
  const inside = more.some((t) => t.path === tabOf(route.value.path));
  return (
    <div class="f-frame f-tabs">
      <nav aria-label="Pages">
        {all
          .filter((t) => BAR.includes(t.path))
          .map((t) => (
            <TabLink key={t.path} tab={t} bare={t.path !== "/inbox"} />
          ))}
      </nav>
      <Popover
        label="More"
        class="f-more"
        placement="top-end"
        open={open}
        onOpenChange={setOpen}
        trigger={(props) => (
          <button type="button" {...props} ref={key} class={inside ? "on" : ""}>
            More
            <Icon name="more" size={14} />
          </button>
        )}
      >
        {(more.length > 0 || canOpen("start")) && (
          <nav aria-label="More pages" onClick={() => setOpen(false)}>
            {more.map((t) => (
              <TabLink key={t.path} tab={t} />
            ))}
            {canOpen("start") && (
              <button
                type="button"
                onClick={() => {
                  // The focus goes to More's key first, so that closing the panel gives it back there.
                  // The panel waits until More has closed, or a touch screen closes both.
                  key.current?.focus();
                  requestAnimationFrame(() => requestAnimationFrame(() => openPanel("start")));
                }}
              >
                Start tasks
              </button>
            )}
          </nav>
        )}
        <Session />
      </Popover>
    </div>
  );
}
