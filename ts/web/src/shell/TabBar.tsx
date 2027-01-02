import { useRef, useState } from "preact/hooks";

import { Icon } from "../kit/Icon";
import { Popover } from "../kit/Popover";
import { allKeysOpen } from "./keys";
import { placeNow, type Row, rowOf, rows } from "./pages";
import { canOpen, openPanel } from "./panels";
import { Session } from "./PersonMenu";
import { PageLink } from "./Sidebar";
import { afterClosed } from "./surface";
import "./tabbar.css";

/** The pages a phone's bar has room for beside More. */
const BAR: Row["page"][] = ["home", "tasks", "artifacts"];

/** TabBar is the pages on a phone: three, and More with the rest and the session. */
export function TabBar() {
  const [open, setOpen] = useState(false);
  const key = useRef<HTMLButtonElement>(null);
  const { main, more, foot } = rows();
  const all = [...main, ...more, ...foot];
  const rest = all.filter((r) => !BAR.includes(r.page));
  const inside = rest.some((r) => r.page === rowOf(placeNow()));
  // the focus goes to More's key first, so that closing what opens gives it back there
  const after = (run: () => void) => () => {
    setOpen(false);
    key.current?.focus();
    afterClosed(run);
  };
  return (
    <div class="f-frame f-tabs">
      <nav aria-label="Pages">
        {all
          .filter((r) => BAR.includes(r.page))
          .map((r) => (
            <PageLink key={r.page} row={r} bare />
          ))}
      </nav>
      <Popover
        label="More"
        class="f-more"
        placement="top-end"
        open={open}
        onOpenChange={setOpen}
        trigger={(props) => (
          // the page that is up is in what it opens
          <button type="button" {...props} ref={key} aria-current={inside ? "true" : undefined}>
            <Icon name="more" size={18} />
            More
          </button>
        )}
      >
        {(rest.length > 0 || canOpen("start")) && (
          <nav aria-label="More pages" onClick={() => setOpen(false)}>
            {rest.map((r) => (
              <PageLink key={r.page} row={r} />
            ))}
            {canOpen("start") && (
              <button type="button" onClick={after(() => openPanel("start"))}>
                <Icon name="run" size={18} />
                Start tasks
              </button>
            )}
          </nav>
        )}
        <Session onKeys={after(() => (allKeysOpen.value = true))} />
      </Popover>
    </div>
  );
}
