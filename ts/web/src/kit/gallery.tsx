import { type ComponentChildren, render } from "preact";
import { useState } from "preact/hooks";

import "@fontsource-variable/atkinson-hyperlegible-next/wght.css";
import "@fontsource-variable/atkinson-hyperlegible-mono/wght.css";
import "../../../../docs/design-system/tokens.css";
import "../base.css";
import "../style.css";
import "./gallery.css";
import { followScheme } from "../scheme";
import {
  Button,
  Checkbox,
  DateField,
  Field,
  Fold,
  Icon,
  IconButton,
  Menu,
  OptionGroup,
  Popover,
  SearchField,
  Segmented,
  Select,
  SidePanel,
  Tooltip,
} from ".";
import { iconNames } from "./Icon";
import { Parts } from "./galleryParts";
import { Today } from "./galleryToday";

// Every control in every state, for a look in a browser. No build ships it.

const flows = [
  { value: "Project default", hint: "plan, build, review, PR, finish" },
  { value: "local", hint: "Stops before anything is pushed" },
  { value: "prose", hint: "For docs: build, cleanup, PR" },
];
const agents = [
  { value: "Opus", group: "Claude" },
  { value: "Sonnet", group: "Claude" },
  { value: "Haiku", group: "Claude" },
  { value: "Local model", group: "Other", disabled: true, hint: "Not set up on this machine" },
];
const zones = ["Athens", "Berlin", "Cairo", "Dublin", "Kyiv", "Lisbon", "New York", "Oslo", "Rome", "San Jose"];
const tasks = [
  { id: "HB-221", title: "Timetable tab that shows the delays of each sailing", why: "Built, your move" },
  { id: "HB-175", title: "Replace fare sections with rules per route type", why: "Follow-up of HB-221" },
  { id: "HB-219", title: "Reopened tickets keep their first finish date" },
];

/** Hold keeps a control's value, as a page would. */
function Hold<T>({ start, children }: { start: T; children: (v: T, set: (v: T) => void) => ComponentChildren }) {
  const [v, set] = useState(start);
  return <>{children(v, set)}</>;
}

function Panel() {
  const [open, setOpen] = useState(false);
  const [text, setText] = useState("");
  const [asks, setAsks] = useState(false);
  const close = () => (text && !asks ? setAsks(true) : (setOpen(false), setAsks(false), setText("")));
  return (
    <>
      <Button onClick={() => setOpen(true)}>New task</Button>
      <SidePanel title="New task" open={open} onClose={close}>
        <Field label="Title" value={text} onInput={setText} />
        {asks && <p>Close again to lose the text.</p>}
        <Hold start="Oslo">{(v, set) => <Select label="Office" options={zones} value={v} onChange={set} />}</Hold>
        <Hold start="">{(v, set) => <DateField label="Day" value={v} onCommit={set} />}</Hold>
        <SearchField label="Follows" suggestions={tasks} onPick={() => {}} />
        <div class="g-flow">
          <Button kind="primary" size="large">
            Create task
          </Button>
          <Button kind="quiet" size="large" onClick={close}>
            Cancel
          </Button>
        </div>
      </SidePanel>
    </>
  );
}

function Gallery() {
  const [said, say] = useState("Nothing yet");
  return (
    <main class="g">
      <h1>Controls</h1>
      <p role="status" id="said">
        {said}
      </p>
      <section>
        <h2>Actions</h2>
        <div class="g-flow">
          <Button kind="primary" onClick={() => say("merge")}>
            Merge and finish
          </Button>
          <Button onClick={() => say("review")}>Review again</Button>
          <Button kind="quiet">Cancel</Button>
          <Button kind="danger">Stop the batch</Button>
          <Button busy busyLabel="Sending">
            Send
          </Button>
          <Button disabled>Send</Button>
          <Button kind="primary" size="large">
            Start
          </Button>
          <IconButton icon="copy" label="Copy the id" onClick={() => say("copied")} />
          <IconButton icon="plus" label="New task" kind="raised" />
          <Menu
            label="More for HB-221"
            items={[
              { label: "Move to tomorrow", onSelect: () => say("tomorrow") },
              { label: "Copy the command", onSelect: () => say("command") },
              { label: "Start again", disabled: true, onSelect: () => say("never") },
              { label: "Back to candidates", danger: true, onSelect: () => say("candidates") },
            ]}
          />
          <Tooltip text="Built, then reviewed twice">{(p) => <Button {...p}>Round 2</Button>}</Tooltip>
          <Panel />
        </div>
      </section>
      <section>
        <h2>Choices</h2>
        <div class="g-flow">
          <Hold start="By whose move">
            {(v, set) => <Segmented label="Arrange" options={["By whose move", "Merge order"]} value={v} onChange={set} />}
          </Hold>
          <Hold start="Line">
            {(v, set) => (
              <Popover label="View">
                <OptionGroup
                  legend="Timeline"
                  value={v}
                  onChange={set}
                  options={[
                    { value: "Line", hint: "One stop per task" },
                    { value: "Blocks", hint: "What can go together" },
                  ]}
                />
              </Popover>
            )}
          </Hold>
        </div>
        <Hold start={true}>
          {(v, set) => <Checkbox label="This PR is part one" hint="The task stays open after it merges." checked={v} onChange={set} />}
        </Hold>
        <Checkbox label="Must be done today" checked={false} disabled onChange={() => {}} />
        <Hold start={false}>{(v, set) => <Checkbox label="Select HB-221" hideLabel checked={v} onChange={set} />}</Hold>
        <Hold start="The person who booked">
          {(v, set) => (
            <OptionGroup
              legend="Who should get a reminder?"
              value={v}
              onChange={set}
              options={[
                { value: "The person who booked", hint: "The agent suggests this one" },
                { value: "Every passenger with an email", hint: "Up to 9 messages for one booking" },
                { value: "Nobody", disabled: true, hint: "The project always sends one" },
              ]}
            />
          )}
        </Hold>
        <Fold summary="3 merged today">
          <p>HB-201 Refund emails name the sailing</p>
        </Fold>
      </section>
      <section>
        <h2>Forms</h2>
        <div class="g-cols">
          <Hold start="Refund emails name the sailing">
            {(v, set) => <Field label="Title" value={v} onCommit={(t) => (set(t), say(`saved ${t}`))} />}
          </Hold>
          <Field label="Must land by" defaultValue="25:00" error="Write a time of day, such as 04:00." />
          <Field label="Not before" type="time" hint="On the day it moves to." />
          <Field label="Tell the agent" multiline mono defaultValue="/ship HB-221" />
          <Field label="Reason" disabled defaultValue="Not today" />
          <Hold start="2027-01-14">
            {(v, set) => (
              <DateField label="Day" value={v} min="2026-12-30" hint="Empty is the next working day." onCommit={(d) => (set(d), say(`day ${d || "none"}`))} />
            )}
          </Hold>
          <Hold start="Project default">{(v, set) => <Select label="Flow" options={flows} value={v} onChange={set} />}</Hold>
          <Hold start="Opus">{(v, set) => <Select label="Agent" options={agents} value={v} onChange={set} />}</Hold>
          <Select label="Pace" options={["Default"]} value="Default" disabled onChange={() => {}} />
        </div>
        <SearchField label="Add a task by id or title" suggestions={tasks} onPick={(t) => say(`picked ${t.id}`)} />
        <Hold start="">{(v, set) => <SearchField label="Filter the list" value={v} onInput={set} />}</Hold>
      </section>
      <Parts />
      <Today />
      <section>
        <h2>Icons</h2>
        <div class="g-flow">
          {iconNames.map((n) => (
            <span key={n} title={n}>
              <Icon name={n} size={20} />
            </span>
          ))}
        </div>
      </section>
      <section>
        <h2>At the foot of the page</h2>
        <Hold start="Kyiv">{(v, set) => <Select label="Office" options={zones} value={v} onChange={set} />}</Hold>
      </section>
    </main>
  );
}

followScheme();
render(<Gallery />, document.getElementById("app")!);
