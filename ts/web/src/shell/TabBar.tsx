import { useRef, useState } from "preact/hooks";

import { Icon } from "../kit/Icon";
import { Popover } from "../kit/Popover";
import { canFind, openFinder } from "./finder";
import { Session } from "./LiveState";
import { placeNow, type Tab, tabOf, tabs } from "./pages";
import { TabLink } from "./PageTabs";
import { canOpen, openPanel } from "./panels";
import "./tabbar.css";

/** The pages a phone's bar has room for beside More. */
const BAR: Tab["page"][] = ["now", "inbox", "agents"];

/** TabBar is the pages on a phone: three, and More with the rest and the session. */
export function TabBar() {
  const [open, setOpen] = useState(false);
  const key = useRef<HTMLButtonElement>(null);
  const all = tabs();
  const more: Tab[] = all.filter((t) => !BAR.includes(t.page));
  const inside = more.some((t) => t.page === tabOf(placeNow()));
  // The focus goes to More's key first, so that closing what opens gives it back there.
  // It waits until More has closed, or a touch screen closes both.
  const after = (run: () => void) => () => {
    key.current?.focus();
    requestAnimationFrame(() => requestAnimationFrame(run));
  };
  return (
    <div class="f-frame f-tabs">
      <nav aria-label="Pages">
        {all
          .filter((t) => BAR.includes(t.page))
          .map((t) => (
            <TabLink key={t.page} tab={t} bare={t.page !== "inbox"} />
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
        {(more.length > 0 || canFind() || canOpen("start")) && (
          <nav aria-label="More pages" onClick={() => setOpen(false)}>
            {more.map((t) => (
              <TabLink key={t.page} tab={t} />
            ))}
            {canFind() && (
              <button type="button" onClick={after(openFinder)}>
                Find a task
              </button>
            )}
            {canOpen("start") && (
              <button type="button" onClick={after(() => openPanel("start"))}>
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
