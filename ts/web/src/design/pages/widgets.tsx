import { useState } from "preact/hooks";

import { AgentList } from "../../agents/AgentList";
import { AgentPanel } from "../../agents/AgentPanel";
import { AnsweredAsk } from "../../agents/AnsweredAsk";
import { AnsweredRows } from "../../agents/AnsweredRows";
import { AskCard } from "../../agents/AskCard";
import { agentRows, type AgentRow, groupsOf } from "../../agents/rows";
import { Button, Choices, Field, Segmented, Switch } from "../../kit";
import { ServerLog } from "../../services/ServerLog";
import { OutsideRow, ServerRow } from "../../services/ServerRow";
import { FlowEditor } from "../../settings/FlowEditor";
import { FlowSteps } from "../../settings/FlowSteps";
import { ModelTable, type ModelRow } from "../../settings/ModelTable";
import { PaceCard } from "../../settings/PaceCard";
import { keyed, type Profile } from "../../settings/parts";
import { PartsForm } from "../../settings/PartsForm";
import { SectionNav } from "../../settings/SectionNav";
import { SettingList } from "../../settings/SettingList";
import { SettingRow } from "../../settings/SettingRow";
import { Sure } from "../../settings/Sure";
import { ValueRows } from "../../settings/ValueRows";
import { PanelHost } from "../../shell/PanelHost";
import { StartTasks } from "../../shell/StartTasks";
import { Findings } from "../../task/Findings";
import { FinishPanel } from "../../task/FinishPanel";
import { MovePanel } from "../../task/MovePanel";
import { StandupPick } from "../../task/StandupPick";
import { DayBlocks } from "../../now/DayBlocks";
import { DayFinish } from "../../now/DayFinish";
import { MergeRail } from "../../now/MergeRail";
import { NextTask } from "../../now/NextTask";
import { JustFinished, NextUp, RunningApps } from "../../now/ShortLists";
import { finished } from "../../day";
import { type Draft, type Edits, TaskEdit } from "../../now/TaskEdit";
import { ViewOptions } from "../../now/ViewOptions";
import { Changes } from "../../views/Board";
import { CandidateGroups, type RowState } from "../../views/Candidates";
import { As } from "../pinned";
import * as s from "../samples";
import type { Page, Sample } from "../types";

const none = () => {};
const pause = () => new Promise<void>((r) => setTimeout(r, 400));
const said = (text: string) => async () => {
  await pause();
  return text;
};
const [, next, delays, fares] = s.day.tasks;

export function NextTaskUse() {
  return <NextTask task={s.day.tasks[1]} project={s.P} first why="it touches sign-in" lines={[]} action={<Button kind="primary">Merge and finish</Button>} later={<Button>Put off</Button>} />;
}

export function MergeRailUse() {
  return <MergeRail listing={s.listing} project={s.P} />;
}

export function DayBlocksUse() {
  return <DayBlocks listing={s.listing} project={s.P} />;
}

export function NextUpUse() {
  return <NextUp tasks={s.nextUp} project={s.P} start={async () => {}} />;
}

export function RunningAppsUse() {
  return <RunningApps project={s.P} />;
}

export function JustFinishedUse() {
  return <JustFinished tasks={s.day.tasks.filter(finished)} project={s.P} />;
}

export function ViewOptionsUse() {
  return <ViewOptions timeline list />;
}

/** Editing holds what is typed and saved, as Now does. */
function Editing({ task, busy = "", saved, start = {} }: { task: typeof next; busy?: string; saved?: "group" | "note"; start?: Draft }) {
  const [draft, setDraft] = useState<Draft>(start);
  const edits: Edits = { up: none, down: none, group: none, note: none, putOff: none, remove: none };
  return (
    <TaskEdit
      project={s.P}
      task={task}
      order={["HB-198", task.task!.id, "HB-250", "HB-236", "HB-207", "HB-260"]}
      saved={saved}
      groups={s.day.groups}
      draft={draft}
      patch={(d) => setDraft((was) => ({ ...was, ...d }))}
      edits={edits}
      busy={(what) => what === busy}
      onClose={none}
    />
  );
}

const LONG_NOTE =
  "It changes how a delay is counted, so tell the harbour office before it lands. The old table stays for a week, and the export reads both until then. Mara checks the first evening.";

const IDLE: RowState = { ticked: new Set(["HB-250"]), tick: none, added: new Set(["HB-236"]), busy: [], refused: new Map() };

export function CandidateRowUse() {
  const [ticked, setTicked] = useState(new Set<string>());
  const tick = (id: string, on: boolean) => setTicked(new Set(on ? [...ticked, id] : [...ticked].filter((t) => t !== id)));
  return (
    <CandidateGroups
      rows={s.candidates}
      project={s.P}
      actions={{ add: () => {}, hide: () => {} }}
      state={{ ticked, tick, added: new Set(), busy: [], refused: new Map() }}
    />
  );
}

export function ChangeListUse() {
  return <Changes board={s.board} project={s.P} />;
}

export function AskCardUse() {
  return <AskCard ask={s.ask} />;
}

export function AnsweredAskUse() {
  return <AnsweredAsk ask={s.answered} />;
}

export function AnsweredRowsUse() {
  return (
    <>
      <AnsweredRows asks={s.answeredList} named />
      <PanelHost />
    </>
  );
}

const rows = agentRows(s.agents, s.workspaces, s.runs, [s.ask]);
const groups = groupsOf(rows, s.P);
const agentOf = (task: string) => rows.flatMap((g) => g.rows).find((r) => r.task === task)!;

export function AgentListUse() {
  const [chosen, choose] = useState("p-HB-219");
  return <AgentList groups={groups} chosen={chosen} onChoose={choose} />;
}

export function AgentPanelUse() {
  const [text, setText] = useState("");
  return <AgentPanel row={agentOf("HB-219")} text={text} onText={setText} onSent={() => setText("")} />;
}

const panelOf = (row: AgentRow) => () => <AgentPanel row={row} text="" onText={none} onSent={none} />;

export function ServerListUse() {
  const [open, setOpen] = useState("");
  return (
    <ul class="f-servers">
      {s.servers.map((run) => (
        <ServerRow
          key={run.service}
          run={run}
          project={s.P}
          changed={() => {}}
          log={{ open: open === run.service, toggle: () => setOpen(run.service) }}
        />
      ))}
    </ul>
  );
}

const METHODS = ["Squash", "Merge", "Rebase"];

export function SettingRowUse() {
  const [on, setOn] = useState(false);
  const [saved, setSaved] = useState(false);
  const [ask, setAsk] = useState(false);
  const save = (to: boolean) => {
    setOn(to);
    setAsk(false);
    setSaved(true);
  };
  const undo = () => {
    setOn(!on);
    setSaved(false);
  };
  return (
    <ul class="f-setrows">
      <SettingRow
        label="Fix failed checks"
        about="Sends the failure to the agent."
        onUndo={saved ? undo : undefined}
        ask={ask ? { words: ["An agent will fix a red PR by itself, and push the fix."], onYes: () => save(true), onNo: () => setAsk(false) } : undefined}
      >
        {(by) => <Switch label="Fix failed checks" on={on} describedBy={by} onChange={(to) => (to ? setAsk(true) : save(false))} />}
      </SettingRow>
    </ul>
  );
}

const CARE = keyed([{ step: "plan" }, { step: "implement" }, { step: "review", arg: "local" }, { step: "pr" }, { step: "finish" }]);

const TWICE = keyed([{ step: "implement" }, { step: "cleanup", arg: "prose" }, { step: "pr" }, { step: "cleanup", arg: "code,comments", label: "tidy" }]);

export function FlowEditorUse() {
  const [steps, setSteps] = useState(CARE);
  return <FlowEditor name="careful" steps={steps} known={s.flowSteps} picked={2} onChange={setSteps} />;
}

const MODELS: ModelRow[] = [
  { key: "default", label: "Every step", about: "Planning and building run on this one.", first: true, own: { model: "opus", effort: "high" } },
  { key: "review", label: "Review", about: "The agent that looks for bugs." },
  { key: "cleanup", label: "Clean up", about: "The agent that checks the rules of the text.", under: { value: { model: "haiku" }, whose: "Your default" } },
];

export function ModelTableUse() {
  const [rows, setRows] = useState(MODELS);
  const change = (key: string, own: Profile | undefined) => setRows(rows.map((r) => (r.key === key ? { ...r, own } : r)));
  return <ModelTable label="The project's models" parts={s.modelParts} rows={rows} onChange={change} />;
}

export function SettingListUse() {
  const [method, setMethod] = useState("Squash");
  const [picked, setPicked] = useState(["To do"]);
  return (
    <SettingList title="Candidates" about="Which tasks are offered for Now.">
      <SettingRow label="Ready to pick">
        {() => <Choices label="Ready to pick" options={["Backlog", "To do", "In progress"]} value={picked} onChange={(v, on) => setPicked(on ? [...picked, v] : picked.filter((x) => x !== v))} />}
      </SettingRow>
      <SettingRow label="Merge with">{() => <Segmented label="Merge with" options={METHODS} value={method} onChange={setMethod} />}</SettingRow>
    </SettingList>
  );
}

const nav = (...names: string[]) => names.map((name) => ({ name, href: `#${name}` }));

export function SectionNavUse() {
  const [find, setFind] = useState("");
  const [tasks, flow, review] = nav("Tasks", "Flow", "Review and merge");
  return (
    <div style={{ maxWidth: 240 }}>
      <SectionNav
        find={find}
        onFind={setFind}
        groups={[
          { name: "harbor", items: [tasks, { ...flow, active: true }, { ...review, problem: true }] },
          { name: "You, in every project", items: nav("Notifications") },
        ]}
      />
    </div>
  );
}

const rowOf = (more: Partial<Parameters<typeof SettingRow>[0]>, disabled = false) => () => (
  <ul class="f-setrows">
    <SettingRow label="Merge with" about="How a finished task's PR is merged." {...more}>
      {(by) => <Segmented label="Merge with" options={METHODS} value="Merge" disabled={disabled} describedBy={by} onChange={none} />}
    </SettingRow>
  </ul>
);

export function FindingsUse() {
  return <Findings rounds={s.rounds} href={(round) => `/artifact?n=${round.file?.name}`} readFix={async () => s.fix} />;
}

export function FinishPanelUse() {
  return (
    <FinishPanel
      project={s.P}
      waits={[]}
      calls={{ preview: async () => s.preview(), confirm: async () => "Finished. Merged as 4ff1d34." }}
      working={() => {}}
      done={() => {}}
      close={() => {}}
    />
  );
}

const MAY = { finish: true, start: true, resume: true, forward: true };
const moving = (kind: keyof typeof s.cards) => () => (
  <MovePanel
    card={s.cards[kind]}
    project={s.P}
    may={MAY}
    calls={{ preview: async () => s.preview(), confirm: said("Finished."), start: said("Started."), resume: said("Resumed."), send: said("Sent to the agent.") }}
    here
    asking={false}
    inbox="/notifications"
    waits={[]}
    changed={none}
  />
);

export function StartFormUse() {
  return <StartTasks project={s.P} />;
}

export function StandupPickUse() {
  return <StandupPick pick={s.pick} onAnswer={async () => {}} />;
}

const timelines = (draw: (t: (typeof s.timelines)[number]) => preact.ComponentChildren): Sample[] => s.timelines.map((t) => ({ name: t.name, draw: () => <>{draw(t)}</> }));

export const widgets: Page[] = [
  {
    slug: "next-task",
    title: "NextTask",
    text: "NextTask",
    file: "now/NextTask.tsx",
    use: { NextTaskUse },
    sheets: ["now/nexttask.css", "kit/panel.css", "kit/tone.css"],
    samples: [
      { name: "Not first in the order, with facts under its move", draw: () => <NextTask task={delays} project={s.P} first={false} lines={[{ text: "Deploys alone", tone: "text" }, { text: "Closes in 25 min", tone: "warn" }]} onEdit={none} action={<Button kind="primary">Review again</Button>} /> },
      { name: "Read-only", draw: () => <NextTask task={fares} project={s.P} first lines={[]} /> },
    ],
  },
  {
    slug: "short-lists",
    title: "ShortLists",
    text: "ShortLists",
    file: "now/ShortLists.tsx",
    use: { NextUpUse, RunningAppsUse, JustFinishedUse },
    sheets: ["now/shortlists.css", "task/row.css"],
    samples: [
      { name: "All three", draw: () => <div class="f-shorts"><NextUpUse /><RunningAppsUse /><JustFinishedUse /></div> },
      { name: "A start that is refused", draw: () => <NextUp tasks={s.nextUp} project={s.P} start={() => Promise.reject(new Error("no agent host runs here"))} /> },
      { name: "Read-only", draw: () => <NextUp tasks={s.nextUp} project={s.P} /> },
    ],
  },
  {
    slug: "merge-rail",
    title: "MergeRail",
    text: "MergeRail",
    file: "now/MergeRail.tsx",
    use: { MergeRailUse },
    sheets: ["now/mergerail.css", "now/daykey.css"],
    samples: [
      { name: "Hover and focus", draw: () => <><As state="hover" of=".k.f-agent"><MergeRail listing={s.listing} project={s.P} /></As><As state="focus" of=".k"><MergeRail listing={s.listing} project={s.P} /></As></> },
      ...timelines((t) => <MergeRail listing={t.listing} project={s.P} items={t.items} />),
    ],
  },
  {
    slug: "day-blocks",
    title: "DayBlocks",
    text: "DayBlocks",
    file: "now/DayBlocks.tsx",
    use: { DayBlocksUse },
    sheets: ["now/dayblocks.css", "now/daykey.css"],
    samples: [{ name: "Hover", draw: () => <As state="hover" of=".blk.f-agent"><DayBlocks listing={s.listing} project={s.P} /></As> }, ...timelines((t) => <DayBlocks listing={t.listing} project={s.P} items={t.items} />)],
  },
  {
    slug: "view-options",
    title: "ViewOptions",
    text: "ViewOptions",
    file: "now/ViewOptions.tsx",
    use: { ViewOptionsUse },
    keys: [["V", "Open it from Now"]],
    sheets: ["now/viewoptions.css", "kit/popover.css"],
    samples: [{ name: "A page with no timeline", draw: () => <ViewOptions timeline={false} list /> }],
  },
  {
    slug: "task-edit",
    title: "TaskEdit",
    text: "TaskEdit",
    file: "now/TaskEdit.tsx",
    keys: [["Escape", "Close it"]],
    sheets: ["now/taskedit.css", "kit/tone.css"],
    samples: [
      { name: "Open", draw: () => <Editing task={next} /> },
      { name: "An order that is being saved", draw: () => <Editing task={delays} busy="order" /> },
      { name: "Going back to the candidates", draw: () => <Editing task={fares} start={{ open: "back" }} /> },
      { name: "A new group", draw: () => <Editing task={next} start={{ adding: "after the ferry fair" }} /> },
      { name: "A long note, just saved", draw: () => <Editing task={next} saved="note" start={{ note: LONG_NOTE }} /> },
    ],
  },
  {
    slug: "candidate-row",
    title: "CandidateRow",
    text: "CandidateRow",
    file: "views/Candidates.tsx",
    use: { CandidateRowUse },
    sheets: ["views/candidates.css", "task/row.css", "task/tasklist.css"],
    samples: [
      { name: "One ticked, one added", draw: () => <CandidateGroups rows={s.candidates} project={s.P} actions={{ add: none, hide: none }} state={IDLE} /> },
      { name: "Refused", draw: () => <CandidateGroups rows={s.candidates.slice(2, 3)} project={s.P} actions={{ add: none, hide: none }} state={{ ...IDLE, ticked: new Set(), refused: new Map([["HB-250", { reason: "The day was changed on another device.", fix: "Try again." }]]) }} /> },
      { name: "Read-only", draw: () => <CandidateGroups rows={s.candidates} project={s.P} /> },
    ],
  },
  {
    slug: "change-list",
    title: "ChangeList",
    text: "ChangeList",
    code: "Changes",
    file: "views/Board.tsx",
    use: { ChangeListUse },
    sheets: ["views/changes.css", "views/home.css", "task/row.css", "records/records.css"],
    samples: [
      { name: "The reader is not known", draw: () => <Changes board={{ ...s.board, readerKnown: false }} project={s.P} /> },
      { name: "Nothing changed", draw: () => <Changes board={s.emptyBoard} project={s.P} /> },
    ],
  },
  {
    slug: "ask-card",
    title: "AskCard",
    text: "AskCard",
    file: "agents/AskCard.tsx",
    use: { AskCardUse },
    sheets: ["agents/askcard.css", "kit/panel.css", "kit/optiongroup.css"],
    samples: [{ name: "One question", draw: () => <AskCard ask={s.oneQuestion} /> }],
  },
  {
    slug: "answered-ask",
    title: "AnsweredAsk",
    text: "AnsweredAsk",
    file: "agents/AnsweredAsk.tsx",
    use: { AnsweredAskUse },
    sheets: ["agents/answered.css", "kit/checkbox.css", "kit/optiongroup.css", "kit/facts.css"],
    samples: [
      { name: "Several questions", draw: () => <AnsweredAsk ask={s.answeredTwo} /> },
      { name: "In your own words", draw: () => <AnsweredAsk ask={s.answeredInWords} /> },
      { name: "Its batch was stopped", draw: () => <AnsweredAsk ask={s.closedAsk} /> },
    ],
  },
  {
    slug: "answered-rows",
    title: "AnsweredRows",
    text: "AnsweredRows",
    file: "agents/AnsweredRows.tsx",
    use: { AnsweredRowsUse },
    sheets: ["agents/answered.css", "task/row.css"],
    samples: [{ name: "On a task's page", draw: () => <AnsweredRows asks={[s.answered]} /> }],
  },
  {
    slug: "agent-list",
    title: "AgentList",
    text: "AgentList",
    file: "agents/AgentList.tsx",
    use: { AgentListUse },
    sheets: ["agents/agentlist.css", "task/tasklist.css"],
    samples: [{ name: "Hover", draw: () => <As state="hover"><AgentList groups={groups.slice(0, 1)} chosen="" onChoose={none} /></As> }],
  },
  {
    slug: "agent-panel",
    title: "AgentPanel",
    text: "AgentPanel",
    file: "agents/AgentPanel.tsx",
    use: { AgentPanelUse },
    sheets: ["agents/agentpanel.css", "agents/flow.css", "task/messagebox.css"],
    samples: [
      { name: "It asks you", draw: panelOf(agentOf("HB-198")) },
      { name: "The main session, with no task", draw: panelOf(rows.flatMap((g) => g.rows).find((r) => r.main)!) },
    ],
  },
  {
    slug: "server-list",
    title: "ServerList",
    text: "ServerList",
    code: "ServerRow",
    file: "services/ServerRow.tsx",
    use: { ServerListUse },
    sheets: ["services/serverrow.css"],
    samples: [
      {
        name: "Shared, and started outside f10",
        draw: () => (
          <ul class="f-servers">
            <ServerRow run={s.shared} project={s.P} changed={none} alone />
            <OutsideRow server={s.outside} project={s.P} />
          </ul>
        ),
      },
      { name: "Its log (ServerLog)", draw: () => <ServerLog project={s.P} picked={{ task: "HB-221", service: "web" }} run="web" back={none} /> },
    ],
  },
  {
    slug: "setting-row",
    title: "SettingRow",
    text: "SettingRow",
    file: "settings/SettingRow.tsx",
    use: { SettingRowUse },
    sheets: ["settings/settings.css", "kit/tone.css"],
    keys: [["Escape", "Answer a question with no"]],
    samples: [
      { name: "At its default", draw: rowOf({}) },
      { name: "Changed", draw: rowOf({ reset: { to: "Squash", onReset: none } }) },
      { name: "Your default", draw: rowOf({ yours: true }) },
      { name: "Just saved", draw: rowOf({ onUndo: none, notes: ["project.md sets it too, and that value applies here"] }) },
      { name: "It waits for another", draw: rowOf({ idle: "Counts only while a bug is investigated first." }, true) },
      {
        name: "A wrong value",
        draw: () => (
          <ul class="f-setrows">
            <SettingRow label="Candidates listed" about="How many candidates are listed." error={'"many" is not a positive number'}>
              {(by) => <Field label="Candidates listed" hideLabel invalid describedBy={by} defaultValue="many" />}
            </SettingRow>
          </ul>
        ),
      },
      {
        name: "Changed in the file meanwhile",
        draw: rowOf({
          error: "It changed in the file while you typed. The file now has 20.",
          fix: (
            <>
              <Button>Save mine</Button>
              <Button>Use the file's</Button>
            </>
          ),
        }),
      },
      { name: "A wide control", draw: rowOf({ stack: true }) },
    ],
  },
  {
    slug: "flow-editor",
    title: "FlowEditor",
    text: "FlowEditor",
    file: "settings/FlowEditor.tsx",
    use: { FlowEditorUse },
    sheets: ["settings/settings.css", "kit/tone.css"],
    keys: [["Enter", "Open a step, or press one of its keys"]],
    samples: [
      { name: "Nothing open", draw: () => <FlowEditor name="careful" steps={CARE} known={s.flowSteps} onChange={none} /> },
      {
        name: "A step that cannot stand there",
        draw: () => {
          const steps = [...CARE.slice(0, 3), CARE[4], CARE[3]];
          return <FlowEditor name="careful" steps={steps} known={s.flowSteps} picked={3} wrong={new Map([[3, ["finish comes last, since the daemon runs it once ship is done"]]])} onChange={none} />;
        },
      },
      { name: "A step with several options, twice in the flow", draw: () => <FlowEditor name="text" steps={TWICE} known={s.flowSteps} picked={1} onChange={none} /> },
      { name: "One that cannot be changed here", draw: () => <FlowEditor name="careful" steps={CARE} known={s.flowSteps} picked={2} disabled onChange={none} /> },
      { name: "A question before it is saved (Sure)", draw: () => <Sure words={["A run will now merge its PR by itself, with nobody asked: careful."]} yes="Yes, save it" onYes={none} onNo={none} /> },
    ],
  },
  {
    slug: "model-table",
    title: "ModelTable",
    text: "ModelTable",
    file: "settings/ModelTable.tsx",
    use: { ModelTableUse },
    sheets: ["settings/settings.css", "kit/table.css"],
    samples: [
      { name: "A wrong row", draw: () => <ModelTable label="A wrong row" parts={s.modelParts} rows={[{ ...MODELS[1], own: { model: "gpt" }, wrong: ["no flow has a review entry"] }]} onChange={none} /> },
      { name: "A full model name", draw: () => <ModelTable label="A full model name" parts={s.modelParts} rows={[{ ...MODELS[1], own: { model: "claude-opus-5", effort: "max" } }]} onChange={none} /> },
      { name: "One that cannot be changed here", draw: () => <ModelTable label="Not changed here" parts={s.modelParts} rows={MODELS} disabled onChange={none} /> },
      { name: "A server's parts (PartsForm)", draw: () => <PartsForm parts={s.serverParts} value={{ command: "bin/dev -p $PORT", port: "task", env: { A: "b" } }} onChange={none} /> },
      { name: "A wrong part", draw: () => <PartsForm parts={s.serverParts} value={{ command: "bin/dev", port: "80a" }} wrong={new Map([["port", ['port: "80a" is not task, free or a port number']]])} onChange={none} /> },
    ],
  },
  {
    slug: "section-nav",
    title: "SectionNav",
    text: "SectionNav",
    file: "settings/SectionNav.tsx",
    use: { SectionNavUse },
    sheets: ["settings/settings.css", "kit/tone.css"],
    keys: [["/", "Find a setting"]],
  },
  {
    slug: "setting-list",
    title: "SettingList",
    text: "SettingList",
    file: "settings/SettingList.tsx",
    use: { SettingListUse },
    sheets: ["settings/settings.css"],
    samples: [
      { name: "Settings to read (ValueRows)", draw: () => <ValueRows rows={s.settings.project.slice(-3)} /> },
      { name: "On another device", draw: () => <ValueRows rows={s.withheld} /> },
      { name: "A flow (FlowSteps)", draw: () => <FlowSteps flow={s.settings.flows[0]} /> },
      {
        name: "Paces (PaceCard)",
        draw: () => (
          <div class="f-setpaces">
            {s.settings.paces.map((pace) => (
              <PaceCard key={pace.name} pace={pace} />
            ))}
          </div>
        ),
      },
    ],
  },
  {
    slug: "findings",
    title: "Findings",
    text: "Findings",
    file: "task/Findings.tsx",
    use: { FindingsUse },
    sheets: ["task/rows.css", "kit/tone.css"],
    keys: [["Enter, Space", "Open a finding, or close it"]],
    samples: [
      { name: "Findings with all their parts, each to open", draw: () => <Findings rounds={[s.wholeRound]} href={() => "/artifact"} readFix={async () => s.fix} /> },
      { name: "A round that found nothing", draw: () => <Findings rounds={[{ ...s.rounds[0], findings: [] }]} href={() => "/artifact"} /> },
    ],
  },
  {
    slug: "finish-panel",
    title: "FinishPanel",
    text: "FinishPanel",
    file: "task/FinishPanel.tsx",
    use: { FinishPanelUse },
    keys: [["Escape", "Close it, unless the finish is sent"]],
    sheets: ["task/finishpanel.css"],
    samples: s.finishings.map(([name, f]) => ({
      name,
      draw: () => <DayFinish finishing={f} project={s.P} waits={f.card?.after ? [f.card.after] : []} handoff={f.card ? "/artifact" : undefined} onConfirm={none} onLook={none} onClose={none} />,
    })),
  },
  {
    slug: "move-panel",
    title: "MovePanel",
    text: "MovePanel",
    file: "task/MovePanel.tsx",
    sheets: ["task/movepanel.css", "kit/panel.css"],
    samples: [
      { name: "Your move", draw: moving("you") },
      { name: "An agent's", draw: moving("agent") },
      { name: "f10's own", draw: moving("f10") },
      { name: "f10's own, slow", draw: moving("slow") },
      { name: "Someone else's", draw: moving("other") },
      { name: "Blocked", draw: moving("blocked") },
    ],
  },
  { slug: "start-form", title: "StartForm", text: "StartForm", code: "StartTasks", file: "shell/StartTasks.tsx", use: { StartFormUse }, sheets: ["shell/panels.css"] },
  {
    slug: "standup-pick",
    title: "StandupPick",
    text: "StandupPick",
    file: "task/StandupPick.tsx",
    use: { StandupPickUse },
    sheets: ["task/standuppick.css", "task/document.css"],
    samples: [
      { name: "Answered", draw: () => <StandupPick pick={s.answeredPick} /> },
      { name: "Gone", draw: () => <StandupPick pick={s.pick} gone /> },
      { name: "Read-only", draw: () => <StandupPick pick={s.pick} /> },
    ],
  },
];
