import { useState } from "preact/hooks";

import {
  Button,
  Checkbox,
  Choices,
  Count,
  DateField,
  EmptyState,
  Facts,
  Field,
  Finder,
  Fold,
  IconButton,
  KeyLink,
  Log,
  Menu,
  Notice,
  OptionGroup,
  Panel,
  PickList,
  type PickRow,
  Popover,
  SearchField,
  Segmented,
  Select,
  SidePanel,
  Skeleton,
  Switch,
  Table,
  Tag,
  Tooltip,
  usePick,
} from "../../kit";
import { Hold } from "../Hold";
import { As, Named, Row } from "../pinned";
import { Document } from "../../task/Document";
import * as s from "../samples";
import type { Page } from "../types";

const none = () => {};
const LONG = "A label that somebody wrote without a thought for how wide the window that shows it may turn out to be";

/** keyStates is the key of a part that opens something, hovered and focused. */
const keyStates = (part: preact.ComponentChildren) => () => (
  <Row>
    {(["hover", "focus"] as const).map((state) => (
      <Named key={state} name={state}>
        <As state={state}>{part}</As>
      </Named>
    ))}
  </Row>
);

export function ButtonUse() {
  return (
    <Button kind="primary" onClick={() => {}}>
      Merge and finish
    </Button>
  );
}

const ButtonStates = () => (
  <>
    {([undefined, "primary", "quiet", "danger"] as const).map((kind) => (
      <Row key={kind ?? "plain"}>
        <Named name={kind ?? "no kind"}>
          <Button kind={kind}>Review again</Button>
        </Named>
        <Named name="hover">
          <As state="hover">
            <Button kind={kind}>Review again</Button>
          </As>
        </Named>
        <Named name="focus">
          <As state="focus">
            <Button kind={kind}>Review again</Button>
          </As>
        </Named>
        <Named name="pressed">
          <As state="pressed">
            <Button kind={kind}>Review again</Button>
          </As>
        </Named>
        <Named name="disabled">
          <Button kind={kind} disabled>
            Review again
          </Button>
        </Named>
        <Named name="busy">
          <Button kind={kind} busy busyLabel="Sending">
            Review again
          </Button>
        </Named>
      </Row>
    ))}
  </>
);

export function IconButtonUse() {
  return <IconButton icon="copy" label="Copy the id" onClick={() => {}} />;
}

export function MenuUse() {
  return (
    <Menu
      label="More for HB-221"
      items={[
        { label: "Put off", onSelect: () => {} },
        { label: "Start again", disabled: true, onSelect: () => {} },
        { label: "Back to candidates", danger: true, onSelect: () => {} },
      ]}
    />
  );
}

export function TooltipUse() {
  return <Tooltip text="Built, then reviewed twice">{(trigger) => <Button {...trigger}>Round 2</Button>}</Tooltip>;
}

export function PopoverUse() {
  const [view, setView] = useState("Line");
  return (
    <Popover label="View" placement="bottom-start">
      <OptionGroup legend="Timeline" value={view} onChange={setView} options={["Line", "Blocks"]} />
    </Popover>
  );
}

export function SegmentedUse() {
  const [whose, setWhose] = useState("Mine");
  return <Segmented label="Whose changes" options={["Mine", "Everyone"]} value={whose} onChange={setWhose} />;
}

export function SwitchUse() {
  const [on, setOn] = useState(true);
  return <Switch label="Fix failed checks" on={on} onChange={setOn} />;
}

const DAYS = ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"];

export function ChoicesUse() {
  const [days, setDays] = useState(DAYS.slice(0, 5));
  return <Choices label="Days" options={DAYS} value={days} onChange={(day, on) => setDays(DAYS.filter((d) => (d === day ? on : days.includes(d))))} />;
}

export function OptionGroupUse() {
  const [who, setWho] = useState("The person who booked");
  return (
    <OptionGroup
      legend="Who should get a reminder?"
      value={who}
      onChange={setWho}
      options={[
        { value: "The person who booked", hint: "The agent suggests this one" },
        { value: "Every passenger with an email", hint: "Up to 9 messages for one booking" },
        { value: "Nobody", disabled: true, hint: "The project always sends one" },
      ]}
    />
  );
}

export function CheckboxUse() {
  const [part, setPart] = useState(true);
  return <Checkbox label="This PR is part one" hint="The task stays open after it merges." checked={part} onChange={setPart} />;
}

export function FieldUse() {
  const [title, setTitle] = useState("Refund emails name the sailing");
  return <Field label="Title" value={title} onInput={setTitle} />;
}

export function SelectUse() {
  const [flow, setFlow] = useState("Project default");
  return (
    <Select
      label="Flow"
      value={flow}
      onChange={setFlow}
      options={[
        { value: "Project default", hint: "plan, build, review, PR, finish" },
        { value: "local", hint: "Stops before anything is pushed" },
      ]}
    />
  );
}

export function SearchFieldUse() {
  const [said, say] = useState("");
  return (
    <>
      <SearchField
        label="Add a task by id or title"
        suggestions={[
          { id: "HB-221", title: "Timetable tab that shows the delays of each sailing", why: "Built, your move" },
          { id: "HB-219", title: "Reopened tickets keep their first finish date" },
        ]}
        onPick={(task) => say(`Picked ${task.id}`)}
      />
      <p role="status">{said}</p>
    </>
  );
}

export function DateFieldUse() {
  const [day, setDay] = useState("2027-01-14");
  return <DateField label="Day" value={day} hint="Empty is the next working day." onCommit={setDay} />;
}

export function FoldUse() {
  return (
    <Fold summary="3 merged since 14:05">
      <p>HB-201 Boarding passes load in one request</p>
    </Fold>
  );
}

export function TagUse() {
  return (
    <Tag tone="ok" icon="check">
      In Now
    </Tag>
  );
}

export function CountUse() {
  return <Count n={3} label="agents wait for you" you />;
}

export function FactsUse() {
  return (
    <Facts
      rows={[
        ["Priority", "High"],
        ["Status", "In progress, in Notion"],
      ]}
    />
  );
}

export function TableUse() {
  return (
    <Table
      label="Batches"
      columns={[
        { key: "id", label: "Batch" },
        { key: "state", label: "State" },
        { key: "tasks", label: "Tasks", num: true },
      ]}
      rows={[
        { id: "12", state: "Running", tasks: 10 },
        { id: "11", state: "Done", tasks: 1 },
      ]}
    />
  );
}

export function LogUse() {
  return <Log label="Log of web" text={"GET /timetable 200 in 12ms\nGET /fares 200 in 9ms"} />;
}

const Following = () => (
  <Hold start={s.log}>
    {(lines, set) => (
      <>
        <Log label="Log of api" text={lines} />
        <Button onClick={() => set(`${lines}\nGET /api/delays 200 in 12ms`)}>Add a line</Button>
      </>
    )}
  </Hold>
);

export function NoticeUse() {
  return (
    <Notice tone="bad" fix="Run the finish in a terminal." action={<Button>Try again</Button>}>
      This finish has questions the page cannot answer.
    </Notice>
  );
}

export function PanelUse() {
  return <Panel tab="Your answer is needed">The one that needs you has the yellow tab.</Panel>;
}

export function SidePanelUse() {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button onClick={() => setOpen(true)}>New task</Button>
      <SidePanel title="New task" lead="It goes to the project's tracker." open={open} onClose={() => setOpen(false)}>
        <Field label="Title" />
        <Select label="Office" options={["Lisbon", "Oslo"]} value="Oslo" onChange={() => {}} />
        <Button kind="primary" size="large" onClick={() => setOpen(false)}>
          Create task
        </Button>
      </SidePanel>
    </>
  );
}

const PICKS: PickRow[] = s.found.map(({ id, title }) => ({ id, title }));

export function PickListUse() {
  const [text, setText] = useState("");
  const [said, say] = useState("");
  const pick = usePick({ rows: PICKS, text, onPick: (r) => say(`Picked ${r.id}`), onEnter: (r) => r && say(`Picked ${r.id}`) });
  return (
    <>
      <div class="f-field">
        <textarea aria-label="Note" placeholder="The arrows and Enter choose while you write" value={text} onInput={(e) => setText(e.currentTarget.value)} {...(pick.field as object)} />
      </div>
      <PickList label="Tasks" note={said} {...pick.list} />
    </>
  );
}

const Picks = ({ rows, note }: { rows: PickRow[]; note?: string }) => {
  const pick = usePick({ rows, text: "", onPick: none, onEnter: none });
  return <PickList label="Tasks" note={note} {...pick.list} />;
};

export function FinderUse() {
  const [open, setOpen] = useState(true);
  const [text, setText] = useState("");
  return (
    <>
      <Button onClick={() => setOpen(true)}>Find a task</Button>
      <Finder label="Find a task" open={open} onClose={() => setOpen(false)} text={text} onInput={setText} head="Opened last" rows={PICKS} onPick={() => setOpen(false)} />
    </>
  );
}

const found = (o: { text?: string; head?: string; rows: PickRow[]; note?: string }) => () => (
  <Finder label="Find a task" open onClose={none} onInput={none} onPick={none} text="" {...o} />
);
const act = (title: string, off = false): PickRow => ({ id: "act", title, act: true, off });

/** Read is a document in the wide form, with links over its title. */
const Read = ({ back }: { back?: boolean }) => {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button onClick={() => setOpen(true)}>{back ? "Open it from another" : "Open a plan"}</Button>
      <SidePanel
        wide
        title="Timetable tab: the plan"
        links={
          <>
            {back && <a href="#">Back to Autumn audit</a>}
            <a href="#">Open full page</a>
          </>
        }
        open={open}
        onClose={() => setOpen(false)}
      >
        <Document text={s.planText} />
      </SidePanel>
    </>
  );
};

const Unsent = () => {
  const [open, setOpen] = useState(false);
  const [text, setText] = useState("");
  const [asks, setAsks] = useState(false);
  const close = () => (text && !asks ? setAsks(true) : (setOpen(false), setAsks(false), setText("")));
  return (
    <>
      <Button onClick={() => setOpen(true)}>Write something in it</Button>
      <SidePanel title="New task" open={open} onClose={close}>
        <Field label="Title" value={text} onInput={setText} />
        <DateField label="Day" value="" onCommit={none} />
        <SearchField label="Follows" suggestions={s.suggestions} onPick={none} />
        {asks && <Notice tone="warn">Close again to lose the text.</Notice>}
      </SidePanel>
    </>
  );
};

export function SkeletonUse() {
  return <Skeleton of="tasks" head rows={4} />;
}

export function EmptyStateUse() {
  return (
    <EmptyState title="Nothing waits for you" action={<Button>Add a task</Button>}>
      An agent's question shows here.
    </EmptyState>
  );
}

const LIST_KEYS: [string, string][] = [
  ["Enter, Space", "Open the list, and pick the marked option"],
  ["Arrows, Home, End", "Move the mark"],
  ["A letter", "Mark the next option that starts with it"],
  ["Escape", "Close the list and keep the value"],
  ["Tab", "Close the list and go on"],
];
const LIST = ["kit/field.css", "kit/icon.css", "kit/list.css"];
const BUTTON = ["kit/button.css", "kit/icon.css", "kit/tone.css", "kit/tooltip.css"];

export const controls: Page[] = [
  {
    slug: "button",
    title: "Button",
    text: "Button",
    kit: ["Button", "KeyLink"],
    file: "kit/Button.tsx",
    use: { ButtonUse },
    sheets: BUTTON,
    keys: [["Enter, Space", "Press it. A busy one takes no second press"]],
    samples: [
      { name: "Every kind in every state", draw: ButtonStates },
      { name: "Large", draw: () => <Button kind="primary" size="large">Start</Button> },
      { name: "With an icon", draw: () => <Button icon="left">All servers</Button> },
      { name: "Long text", draw: () => <div class="d-wide"><Button>{LONG}</Button></div> },
      {
        name: "A link that looks like a key (KeyLink)",
        draw: () => (
          <Row>
            <KeyLink href="/pick">Pick tasks</KeyLink>
            <KeyLink href="https://github.com/acme/harbor/pull/381" out>
              Open PR
            </KeyLink>
          </Row>
        ),
      },
    ],
  },
  {
    slug: "icon-button",
    title: "IconButton",
    text: "IconButton",
    kit: ["IconButton"],
    file: "kit/Button.tsx",
    use: { IconButtonUse },
    sheets: BUTTON,
    keys: [["Enter, Space", "Press it"]],
    samples: [
      {
        name: "States",
        draw: () => (
          <Row>
            {(["hover", "focus", "pressed"] as const).map((state) => (
              <Named key={state} name={state}>
                <As state={state}>
                  <IconButton icon="more" label="More" />
                </As>
              </Named>
            ))}
            <Named name="disabled">
              <IconButton icon="more" label="More" disabled />
            </Named>
            <Named name="raised">
              <IconButton icon="plus" label="New task" kind="raised" />
            </Named>
          </Row>
        ),
      },
    ],
  },
  {
    slug: "menu",
    title: "Menu",
    text: "Menu",
    kit: ["Menu"],
    file: "kit/Menu.tsx",
    use: { MenuUse },
    sheets: ["kit/menu.css"],
    keys: LIST_KEYS,
    samples: [
      { name: "Its key", draw: keyStates(<Menu label="More" items={[{ label: "Put off", onSelect: none }]} />) },
      { name: "One action, with a long name", draw: () => <Menu label="More" items={[{ label: LONG, onSelect: none }]} /> },
    ],
  },
  {
    slug: "popover",
    title: "Popover",
    text: "Popover",
    kit: ["Popover"],
    file: "kit/Popover.tsx",
    use: { PopoverUse },
    sheets: ["kit/popover.css"],
    keys: [
      ["Enter, Space", "Open the panel"],
      ["Escape", "Close it, and give the focus back to its key"],
    ],
    samples: [{ name: "Its key", draw: keyStates(<Popover label="View">Nothing to choose</Popover>) }],
  },
  { slug: "tooltip", title: "Tooltip", text: "Tooltip", kit: ["Tooltip"], file: "kit/Tooltip.tsx", use: { TooltipUse }, sheets: ["kit/tooltip.css"], keys: [["Tab", "Show it on the control that takes the focus"], ["Escape", "Hide it"]] },
  {
    slug: "switch",
    title: "Switch",
    text: "Switch",
    kit: ["Switch"],
    file: "kit/Switch.tsx",
    use: { SwitchUse },
    sheets: ["kit/switch.css"],
    keys: [["Space", "Turn it on or off"]],
    samples: [
      { name: "Off", draw: () => <Switch label="Leave notes" on={false} onChange={none} /> },
      {
        name: "Focus",
        draw: () => (
          <As state="focus" of="input">
            <Switch label="Leave notes" on onChange={none} />
          </As>
        ),
      },
      { name: "Disabled", draw: () => <Switch label="Leave notes" on disabled onChange={none} /> },
    ],
  },
  {
    slug: "choices",
    title: "Choices",
    text: "Choices",
    kit: ["Choices"],
    file: "kit/Choices.tsx",
    use: { ChoicesUse },
    sheets: ["kit/choices.css"],
    keys: [
      ["Tab", "Go to the next choice"],
      ["Space", "Pick it, or drop it"],
    ],
    samples: [
      {
        name: "Focus",
        draw: () => (
          <As state="focus" of="input">
            <Choices label="Days" options={DAYS} value={["Tue"]} onChange={none} />
          </As>
        ),
      },
      { name: "Disabled", draw: () => <Choices label="Days" options={DAYS} value={["Mon", "Tue"]} disabled onChange={none} /> },
    ],
  },
  {
    slug: "segmented",
    title: "Segmented",
    text: "Segmented",
    kit: ["Segmented"],
    file: "kit/Segmented.tsx",
    use: { SegmentedUse },
    sheets: ["kit/segmented.css"],
    keys: [
      ["Tab", "Go to the next filter"],
      ["Enter, Space", "Pick it"],
    ],
    samples: [
      {
        name: "Focus",
        draw: () => (
          <As state="focus" of="button:last-child">
            <Segmented label="Filter" options={["All", "Started", "Not started"]} value="All" onChange={none} />
          </As>
        ),
      },
    ],
  },
  {
    slug: "option-group",
    title: "OptionGroup",
    text: "OptionGroup",
    kit: ["OptionGroup"],
    file: "kit/OptionGroup.tsx",
    use: { OptionGroupUse },
    sheets: ["kit/checkbox.css", "kit/optiongroup.css"],
    keys: [["Arrows", "Pick the option before or after"]],
    samples: [
      { name: "Focus", draw: () => <As state="focus" of="input"><OptionGroup legend="Merge it now?" options={["yes", "no"]} value="yes" onChange={none} /></As> },
      { name: "Disabled", draw: () => <OptionGroup legend="Merge it now?" options={["yes", "no"]} value="yes" disabled onChange={none} /> },
      { name: "Long text", draw: () => <OptionGroup legend={LONG} options={[{ value: LONG, hint: LONG }, "no"]} value="no" onChange={none} /> },
    ],
  },
  {
    slug: "checkbox",
    title: "Checkbox",
    text: "Checkbox",
    kit: ["Checkbox"],
    file: "kit/Checkbox.tsx",
    use: { CheckboxUse },
    sheets: ["kit/checkbox.css"],
    keys: [["Space", "Turn it on or off"]],
    samples: [
      {
        name: "States",
        draw: () => (
          <Row>
            <Named name="off">
              <Hold start={false}>{(v, set) => <Checkbox label="Add it to Now" checked={v} onChange={set} />}</Hold>
            </Named>
            <Named name="focus">
              <As state="focus">
                <Checkbox label="Add it to Now" checked onChange={none} />
              </As>
            </Named>
            <Named name="disabled">
              <Checkbox label="Tell me when it merges" checked={false} disabled onChange={none} />
            </Named>
            <Named name="disabled, on">
              <Checkbox label="Tell me when it merges" checked disabled onChange={none} />
            </Named>
            <Named name="its label hidden">
              <Hold start={false}>{(v, set) => <Checkbox label="Select HB-221" hideLabel checked={v} onChange={set} />}</Hold>
            </Named>
          </Row>
        ),
      },
      { name: "Long text", draw: () => <Checkbox label={LONG} hint={LONG} checked={false} onChange={none} /> },
    ],
  },
  {
    slug: "field",
    title: "Field",
    text: "Field",
    kit: ["Field"],
    file: "kit/Field.tsx",
    use: { FieldUse },
    sheets: ["kit/field.css"],
    keys: [["Enter", "Save a field that saves when it is left"]],
    samples: [
      { name: "Focus", draw: () => <As state="focus"><Field label="Title" /></As> },
      { name: "A hint", draw: () => <Field label="Not before" type="time" hint="On the day it moves to." /> },
      { name: "An error", draw: () => <Field label="Must land by" defaultValue="25:00" error="Write a time of day, such as 04:00." /> },
      { name: "Disabled", draw: () => <Field label="Reason" disabled defaultValue="Users are on" /> },
      { name: "Empty, with an example", draw: () => <Field label="Tasks" mono placeholder="HB-1 HB-2" /> },
      { name: "Several lines", draw: () => <Field label="Tell the agent" multiline mono defaultValue="/ship HB-221" /> },
      { name: "A text that grows", draw: () => <Field label="Note" multiline grow rows={2} defaultValue={`${LONG}. ${LONG}. ${LONG}.`} /> },
      { name: "Long text", draw: () => <Field label={LONG} hint={LONG} defaultValue={LONG} /> },
    ],
  },
  {
    slug: "select",
    title: "Select",
    text: "Select",
    kit: ["Select"],
    file: "kit/Select.tsx",
    use: { SelectUse },
    sheets: LIST,
    keys: LIST_KEYS,
    samples: [
      {
        name: "States",
        draw: () => (
          <Row>
            <Named name="hover">
              <As state="hover">
                <Select label="Pace" options={["Default"]} value="Default" onChange={none} />
              </As>
            </Named>
            <Named name="focus">
              <As state="focus">
                <Select label="Pace" options={["Default"]} value="Default" onChange={none} />
              </As>
            </Named>
            <Named name="disabled">
              <Select label="Pace" options={["Default"]} value="Default" disabled onChange={none} />
            </Named>
          </Row>
        ),
      },
      { name: "Groups, and an option that is off", draw: () => <Hold start="Opus">{(v, set) => <Select label="Agent" options={s.models} value={v} onChange={set} />}</Hold> },
      { name: "Hints", draw: () => <Hold start="local">{(v, set) => <Select label="Flow" options={s.flows} value={v} onChange={set} hint="For this start alone." />}</Hold> },
      {
        name: "Past eight options. It opens upward where there is no room below",
        draw: () => <Hold start="Kyiv">{(v, set) => <Select label="Office" options={s.offices} value={v} onChange={set} />}</Hold>,
      },
    ],
  },
  {
    slug: "search-field",
    title: "SearchField",
    text: "SearchField",
    kit: ["SearchField"],
    file: "kit/SearchField.tsx",
    use: { SearchFieldUse },
    sheets: LIST,
    keys: [
      ["Arrows", "Move the mark"],
      ["Enter", "Pick the marked one"],
      ["Escape", "Close the list and keep the text"],
    ],
    samples: [
      {
        name: "Beside other controls",
        draw: () => (
          <Row>
            <Hold start="">{(v, set) => <SearchField label="Filter the list" value={v} onInput={set} />}</Hold>
            <Popover label="View">It starts as far under the input as under its key.</Popover>
            <Segmented label="Filter" options={["All", "Started"]} value="All" onChange={none} />
          </Row>
        ),
      },
      { name: "Filters a list", draw: () => <Hold start="">{(v, set) => <SearchField label="Filter the list" value={v} onInput={set} />}</Hold> },
      { name: "Focus", draw: () => <As state="focus"><SearchField label="Filter the list" value="" onInput={none} /></As> },
      { name: "Long text", draw: () => <SearchField label="Filter the list" value={LONG} onInput={none} /> },
      { name: "Suggestions with long titles", draw: () => <SearchField label={LONG} suggestions={[{ id: "HARBOR-12345", title: LONG, why: LONG }]} onPick={none} /> },
      { name: "Nothing to offer", draw: () => <SearchField label="Follows" suggestions={[]} onPick={none} /> },
      { name: "Disabled", draw: () => <SearchField label="Filter the list" value="" disabled onInput={none} /> },
    ],
  },
  {
    slug: "pick-list",
    title: "PickList",
    text: "PickList",
    kit: ["PickList"],
    file: "kit/PickList.tsx",
    use: { PickListUse },
    sheets: ["kit/icon.css", "kit/list.css", "kit/picklist.css"],
    keys: [
      ["Arrows", "Move the mark"],
      ["Enter", "Pick the marked one"],
    ],
    samples: [
      { name: "Something to do as the last row", draw: () => <Picks rows={[...PICKS.slice(0, 2), act("Search GitHub too")]} /> },
      { name: "A second line, and long titles", draw: () => <Picks rows={[...s.suggestions, { id: "HARBOR-12345", title: LONG, why: LONG }]} /> },
      { name: "While it is asked", draw: () => <Picks rows={[...PICKS.slice(0, 2), act("Asking GitHub…", true)]} /> },
      { name: "Nothing found", draw: () => <Picks rows={[]} note="No open task in GitHub matches. A closed one opens by its id." /> },
    ],
  },
  {
    slug: "finder",
    title: "Finder",
    text: "Finder",
    kit: ["Finder"],
    file: "kit/Finder.tsx",
    use: { FinderUse },
    sheets: ["kit/field.css", "kit/finder.css", "kit/icon.css", "kit/sidepanel.css"],
    frames: "all",
    keys: [
      ["⌘K, Ctrl K", "Open it from any page, and close it"],
      ["Arrows", "Move the mark"],
      ["Enter", "Open the marked one"],
      ["Escape", "Close it, and give the focus back"],
    ],
    samples: [
      { name: "The tasks opened last", draw: found({ head: "Opened last", rows: PICKS }), height: 380 },
      { name: "What this machine has read", draw: found({ text: "sailing", rows: [...PICKS.slice(0, 2), act("Search GitHub too")] }), height: 300 },
      { name: "An id nobody read here, over a longer one", draw: found({ text: "HB-22", rows: [act("Read HB-22 from GitHub"), PICKS[0]] }), height: 260 },
      { name: "While the tracker is asked", draw: found({ text: "pier", rows: [act("Asking GitHub…", true)], note: "No task read on this machine matches." }), height: 220 },
      { name: "The tracker failed", draw: found({ text: "sailing", rows: [PICKS[0], act("Search GitHub again")], note: "Could not ask GitHub: rate limited until 14:20" }), height: 280 },
      { name: "Nothing anywhere", draw: found({ text: "zeppelin", rows: [], note: "No open task in GitHub matches. A closed one opens by its id." }), height: 200 },
      { name: "Many, with long titles", draw: found({ text: "h", rows: Array.from({ length: 20 }, (_, i) => ({ id: `HARBOR-${i + 1}`, title: i % 3 ? "Print the timetable" : LONG })) }), height: 560 },
    ],
  },
  {
    slug: "date-field",
    title: "DateField",
    text: "DateField",
    kit: ["DateField"],
    file: "kit/DateField.tsx",
    use: { DateFieldUse },
    sheets: ["kit/datefield.css", "kit/field.css", "kit/icon.css"],
    keys: [
      ["Enter", "Save the date typed"],
      ["Arrows", "In the calendar, go to the day or the week beside"],
      ["Page Up, Page Down", "Go to the month before or after"],
      ["Escape", "Close the calendar"],
    ],
    samples: [
      { name: "Empty", draw: () => <DateField label="Day" value="" onCommit={none} /> },
      { name: "Focus", draw: () => <As state="focus"><DateField label="Day" value={s.today} onCommit={none} /></As> },
      { name: "Disabled", draw: () => <DateField label="Day" value={s.today} disabled onCommit={none} /> },
      { name: "No day before today", draw: () => <Hold start={s.today}>{(v, set) => <DateField label="Day" value={v} min={s.today} onCommit={set} />}</Hold> },
    ],
  },
  {
    slug: "tag",
    title: "Tag",
    text: "Tag",
    kit: ["Tag"],
    file: "kit/Tag.tsx",
    use: { TagUse },
    sheets: ["kit/tag.css", "kit/tone.css"],
    samples: [
      {
        name: "Tones",
        draw: () => (
          <Row>
            <Tag>High</Tag>
            <Tag tone="you">Needs your OK</Tag>
            <Tag tone="agent" icon="run">
              Starting
            </Tag>
            <Tag tone="warn">Read 2h ago</Tag>
            <Tag tone="bad">Closed unmerged</Tag>
          </Row>
        ),
      },
    ],
  },
  {
    slug: "count",
    title: "Count",
    text: "Count",
    kit: ["Count"],
    file: "kit/Count.tsx",
    use: { CountUse },
    sheets: ["kit/count.css", "kit/tone.css"],
    samples: [
      { name: "Any other page's", draw: () => <Count n={12} label="open tasks" /> },
      { name: "Zero, which is not drawn", draw: () => <span class="f-muted">[<Count n={0} label="open tasks" />]</span> },
    ],
  },
  {
    slug: "facts",
    title: "Facts",
    text: "Facts",
    kit: ["Facts"],
    file: "kit/Facts.tsx",
    use: { FactsUse },
    sheets: ["kit/facts.css"],
    samples: [
      { name: "Long text", draw: () => <Facts rows={[["Deploy", LONG]]} /> },
      { name: "An empty one, which is left out", draw: () => <Facts rows={[["Priority", "High"], ["Size", ""]]} /> },
    ],
  },
  {
    slug: "table",
    title: "Table",
    text: "Table",
    kit: ["Table"],
    file: "kit/Table.tsx",
    use: { TableUse },
    sheets: ["kit/table.css", "kit/tone.css"],
    samples: [{ name: "Wider than its place", draw: () => <Table label="Checks" columns={["a", "b", "c", "d"].map((key) => ({ key, label: LONG.slice(0, 40) }))} rows={[{ a: 1, b: 2, c: 3, d: 4 }]} /> }],
  },
  {
    slug: "log",
    title: "Log",
    text: "Log",
    kit: ["Log"],
    file: "kit/Log.tsx",
    use: { LogUse },
    sheets: ["kit/log.css"],
    samples: [
      { name: "Follows the end", draw: Following },
      { name: "Nothing in it", draw: () => <Log label="Log of docs" text="" /> },
    ],
  },
  {
    slug: "notice",
    title: "Notice",
    text: "Notice",
    kit: ["Notice"],
    file: "kit/Notice.tsx",
    use: { NoticeUse },
    sheets: ["kit/notice.css", "kit/tone.css"],
    samples: [
      { name: "No tone", draw: () => <Notice>A standup is asking what comes next.</Notice> },
      { name: "It worked", draw: () => <Notice tone="ok">Merged as 4ff1d34.</Notice> },
      { name: "Take care", draw: () => <Notice tone="warn">GitHub is rate limited until 14:20. Showing what it said 12 min ago.</Notice> },
      { name: "Long text", draw: () => <Notice tone="warn" fix={LONG} action={<Button>Try again</Button>}>{LONG}</Notice> },
    ],
  },
  { slug: "panel", title: "Panel", text: "Panel", kit: ["Panel"], file: "kit/Panel.tsx", use: { PanelUse }, sheets: ["kit/panel.css"], samples: [{ name: "With no tab", draw: () => <Panel>A panel is one thing on a surface of its own.</Panel> }] },
  {
    slug: "side-panel",
    title: "SidePanel",
    text: "SidePanel",
    kit: ["SidePanel"],
    file: "kit/SidePanel.tsx",
    use: { SidePanelUse },
    sheets: ["kit/sidepanel.css"],
    keys: [
      ["Escape", "Close it, and give the focus back to what opened it"],
      ["Tab", "Go round the controls inside"],
    ],
    samples: [
      { name: "Wide, for reading", draw: () => <Read /> },
      { name: "Wide, with a way back", draw: () => <Read back /> },
      { name: "It asks before text is lost", draw: Unsent },
    ],
  },
  {
    slug: "fold",
    title: "Fold",
    text: "Fold",
    kit: ["Fold"],
    file: "kit/Fold.tsx",
    use: { FoldUse },
    sheets: ["kit/fold.css"],
    keys: [["Enter, Space", "Open or close it"]],
    samples: [{ name: "Open", draw: () => <Fold summary="2 earlier verdicts" open><p>Rethink, then proceed.</p></Fold> }],
  },
  {
    slug: "empty-state",
    title: "EmptyState",
    text: "EmptyState",
    kit: ["EmptyState"],
    file: "kit/EmptyState.tsx",
    use: { EmptyStateUse },
    sheets: ["kit/emptystate.css"],
    samples: [{ name: "With no next step", draw: () => <EmptyState title="Nothing changed" /> }],
  },
  {
    slug: "skeleton",
    title: "Skeleton",
    text: "Skeleton",
    kit: ["Skeleton"],
    file: "kit/Skeleton.tsx",
    use: { SkeletonUse },
    sheets: ["kit/skeleton.css", "kit/tone.css"],
    samples: [
      { name: "Rows", draw: () => <Skeleton of="rows" rows={4} /> },
      { name: "Text", draw: () => <Skeleton of="text" /> },
      { name: "Panel", draw: () => <Skeleton of="panel" /> },
      { name: "The line under a title", draw: () => <Skeleton of="line" /> },
    ],
  },
];
