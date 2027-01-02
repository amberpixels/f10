import { useRef, useState } from "preact/hooks";

import type { Option } from "../kit/options";
import { OptionGroup } from "../kit/OptionGroup";
import { Popover } from "../kit/Popover";
import { useKeys } from "../shell/keys";
import { listView, setTimeline, timelineOf, timelineView } from "./view";
import "./viewoptions.css";

/** ViewOptions is one key that holds how Now is drawn. A part the page does not show has no choice in it. named says the project's layout names the timeline. */
export function ViewOptions(props: { timeline: boolean; list: boolean; named?: boolean }) {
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
  const group = (legend: string, options: Option[], value: string, set: (v: string) => void) => <OptionGroup legend={legend} options={options} value={value} onChange={set} />;
  return (
    <div ref={at} class={props.list ? "f-viewkey" : "f-viewkey wide-only"}>
      <Popover label="View" class="f-view" open={open} onOpenChange={setOpen}>
        {props.timeline && <div class="wide-only">{group("Timeline", timelineView.options, timelineOf(!!props.named), (v) => setTimeline(v, !!props.named))}</div>}
        {props.list && group("List", listView.options, listView.now.value, listView.set)}
      </Popover>
    </div>
  );
}
