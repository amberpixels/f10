import { useRef, useState } from "preact/hooks";

import { OptionGroup } from "../kit/OptionGroup";
import { Popover } from "../kit/Popover";
import { useKeys } from "../shell/keys";
import { listView, timelineView } from "./view";
import "./viewoptions.css";

/** ViewOptions is one key that holds how Today is drawn. A part the page does not show has no choice in it. */
export function ViewOptions(props: { timeline: boolean; list: boolean }) {
  const [open, setOpen] = useState(false);
  const at = useRef<HTMLDivElement>(null);
  const show = () => {
    // the panel hangs under its key, which a scrolled page has left behind
    at.current?.scrollIntoView({ block: "nearest" });
    setOpen(true);
  };
  const any = props.timeline || props.list;
  useKeys(any ? [{ key: "V", label: "View", run: show, last: true }] : []);
  if (!any) return null;
  const group = (legend: string, { options, now, set }: typeof listView) => <OptionGroup legend={legend} options={options} value={now.value} onChange={set} />;
  return (
    <div ref={at} class={props.list ? "f-viewkey" : "f-viewkey wide-only"}>
      <Popover label="View" class="f-view" open={open} onOpenChange={setOpen}>
        {props.timeline && <div class="wide-only">{group("Timeline", timelineView)}</div>}
        {props.list && group("List", listView)}
      </Popover>
    </div>
  );
}
