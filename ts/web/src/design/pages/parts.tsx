import { useLayoutEffect, useRef, useState } from "preact/hooks";

import { Button, Field, MentionList, type PickRow, usePick } from "../../kit";
import { ArtifactList } from "../../records/ArtifactList";
import { DemoCards } from "../../records/DemoCards";
import { Bundle, type BundleActions } from "../../task/Bundle";
import { FileList } from "../../task/FileList";
import { Document } from "../../task/Document";
import { ExternalLink, PrLink, TaskLink, TrackerLink } from "../../task/links";
import { MentionField } from "../../task/MentionField";
import { MoveLine, Mover } from "../../task/Mover";
import { OpenRow } from "../../task/OpenRow";
import { SignOff } from "../../task/SignOff";
import { Steps } from "../../task/Steps";
import { TaskHeader } from "../../task/TaskHeader";
import { TaskList } from "../../task/TaskList";
import { TaskRow } from "../../task/TaskRow";
import { Verdict, Verdicts } from "../../task/Verdict";
import { As, Named, Row } from "../pinned";
import * as s from "../samples";
import type { Page } from "../types";

const [mine, long, agents, other, blocked, noTask, done] = s.items;
const LINKED = [
  "https://github.com/acme/harbor/pull/386 reads the feed, and https://gitlab.com/acme/quay/-/merge_requests/12 sends it.",
  "[The harbour office's list of words](https://www.notion.so/acme/Delays-0123456789abcdef0123456789abcdef) says how a delay is named, see also https://www.notion.so/acme/Ferry-fair-0123456789abcdef0123456789abcdef and https://example.com/tides.",
  "It follows https://github.com/other/feed/issues/7. In code an address stays: `https://github.com/acme/harbor/pull/386`.",
].join("\n\n");

const pause = () => new Promise<void>((r) => setTimeout(r, 400));

/** Changes that are taken, all but one for "nobody", which is refused. */
const bundling: BundleActions = {
  give: pause,
  needs: async (_task, who) => {
    await pause();
    if (who === "nobody") throw new Error("nobody is not a person\nfix: Write a name.");
  },
  add: pause,
};

export function TaskLinkUse() {
  return <TaskLink task={{ id: "HB-221", title: "Timetable tab that shows the delays of each sailing" }} project={s.P} />;
}

export function MentionFieldUse() {
  const [text, setText] = useState("Wait for @sail");
  return <MentionField project={s.P} label="Note" value={text} onInput={setText} />;
}

/** Mentioning is a field with its list open, as it is while a person types. */
function Mentioning({ text, rows, note, first = rows.find((r) => !r.act)?.id ?? "", multiline }: { text: string; rows: PickRow[]; note?: string; first?: string; multiline?: boolean }) {
  const root = useRef<HTMLDivElement>(null);
  const [up, setUp] = useState(false);
  useLayoutEffect(() => setUp(true), []);
  const pick = usePick({ rows, text, first, onPick: () => {}, onEnter: () => {} });
  return (
    <div ref={root}>
      <Field
        label={multiline ? "What and why" : "Note"}
        multiline={multiline}
        value={text}
        onInput={() => {}}
        assist={{
          attrs: { "aria-autocomplete": "list" },
          onKeyDown: () => {},
          onText: () => {},
          onCursor: () => {},
          onLeave: () => {},
          list: up && (
            <MentionList {...pick.list} label="Tasks" note={note} field={() => root.current?.querySelector("input, textarea") ?? null} at={text.lastIndexOf("@")} onClose={() => {}} />
          ),
        }}
      />
    </div>
  );
}

const PICKS: PickRow[] = s.found.map(({ id, title }) => ({ id, title }));
const act = (title: string, off = false): PickRow => ({ id: "act", title, act: true, off });

export function PrLinkUse() {
  return <PrLink pr={{ number: 386, url: "https://github.com/acme/harbor/pull/386", state: "open", checks: "green" }} />;
}

export function ExternalLinkUse() {
  return <ExternalLink href="http://localhost:3221" icon="server" name="localhost:3221" />;
}

export function StepsUse() {
  return <Steps progress={s.you("built", "review it")} />;
}

export function MoverUse() {
  return <Mover progress={s.you("built", "review it again: 1 commit came after the review")} project={s.P} />;
}

export function TaskRowUse() {
  return (
    <ul class="f-tasks">
      <TaskRow item={s.items[0]} project={s.P} action={<Button>Review again</Button>} />
    </ul>
  );
}

export function TaskListUse() {
  return <TaskList project={s.P} tasks={s.items} action={(t) => t.progress?.viewer && <Button>Review again</Button>} />;
}

export function BundleUse() {
  return <Bundle members={s.members} project={s.P} actions={bundling} open />;
}

export function SignOffUse() {
  return <SignOff task="HB-221" signOff={s.members[1].signOff} actions={bundling} />;
}

export function TaskHeaderUse() {
  return (
    <TaskHeader
      task={s.card.task!}
      back={{ href: "/home", label: "Back to Home" }}
      pr={s.card.pr}
      servers={["http://localhost:3221"]}
      progress={s.card.progress}
      created={s.task.created}
    />
  );
}

const noteOf = (f: (typeof s.artifacts)[number]) => s.artifactNotes.find((n) => n.key === f.key);
export function ArtifactListUse() {
  return <ArtifactList files={s.artifacts} noteOf={noteOf} whole project={s.P} />;
}

export function DemoCardsUse() {
  return <DemoCards project={s.P} read={1} />;
}

export function FileListUse() {
  return <FileList card={s.card} href={(file) => `/artifact?n=${file.name}`} />;
}

export function VerdictUse() {
  return <Verdict verdict={s.verdicts[1]} />;
}

export function OpenRowUse() {
  return (
    <ul class="f-rows">
      <OpenRow word="Verified" tone="f-warn" title="A cancelled sailing counts as on time" brief="B1, high severity" where="delays.go:88, board.go:12-40">
        <p>What the report says of it, in full.</p>
      </OpenRow>
    </ul>
  );
}

const LINKS = ["kit/icon.css", "kit/tone.css", "task/links.css"];
const row = (item: (typeof s.items)[number]) => () => (
  <ul class="f-tasks">
    <TaskRow item={item} project={s.P} />
  </ul>
);

export const parts: Page[] = [
  {
    slug: "task-link",
    title: "TaskLink",
    text: "TaskLink",
    file: "task/links.tsx",
    use: { TaskLinkUse },
    sheets: LINKS,
    samples: [
      { name: "Hover", draw: () => <As state="hover"><TaskLink task={mine.task!} project={s.P} /></As> },
      { name: "Focus", draw: () => <As state="focus"><TaskLink task={mine.task!} project={s.P} /></As> },
      { name: "A second line", draw: () => <TaskLink task={mine.task!} project={s.P}>Follow-up of the fare editor</TaskLink> },
      { name: "In a sentence", draw: () => <p>It waits for <TaskLink task={mine.task!} project={s.P} inline />.</p> },
      { name: "No title known", draw: () => <TaskLink task={{ id: "HB-999" }} project={s.P} /> },
      { name: "Long text", draw: () => <TaskLink task={long.task!} project={s.P} /> },
    ],
  },
  {
    slug: "mention-field",
    title: "MentionField",
    text: "MentionField",
    kit: ["MentionList"],
    file: "task/MentionField.tsx",
    use: { MentionFieldUse },
    sheets: ["kit/field.css", "kit/icon.css", "kit/list.css", "kit/mentionlist.css", "kit/picklist.css"],
    frames: "all",
    keys: [
      ["@ and letters", "Find a task"],
      ["Arrows", "Move the mark"],
      ["Enter, Tab", "Put the marked task in the text. With none marked, what the field does"],
      ["Escape", "Close the list, and keep the text"],
    ],
    samples: [
      { name: "In one line", draw: () => <Mentioning text="Wait for @sail" rows={[...PICKS.slice(0, 2), act("Search GitHub too")]} />, height: 260 },
      { name: "In several lines", draw: () => <Mentioning multiline text={"The timetable is empty after a delay.\nIt began with @sail"} rows={[...PICKS.slice(0, 2), act("Search GitHub too")]} />, height: 320 },
      { name: "No task matches, so nothing is marked", draw: () => <Mentioning text="Ask @pier" rows={[act("Search GitHub")]} note="No task read on this machine matches." />, height: 220 },
      { name: "While the tracker is asked", draw: () => <Mentioning text="Ask @pier" rows={[act("Asking GitHub…", true)]} note="No task read on this machine matches." />, height: 220 },
      { name: "An id nobody read here, over a longer one", draw: () => <Mentioning text="After @HB-22" first="act" rows={[act("Read HB-22 from GitHub"), PICKS[0]]} />, height: 240 },
      { name: "The tracker failed", draw: () => <Mentioning text="Ask @pier" rows={[act("Search GitHub again")]} note="Could not ask GitHub: rate limited until 14:20" />, height: 220 },
      { name: "Many, with long titles", draw: () => <Mentioning multiline text="@h" rows={Array.from({ length: 20 }, (_, i) => ({ id: `HARBOR-${i + 1}`, title: i % 3 ? "Print the timetable" : long.task!.title! }))} />, height: 440 },
    ],
  },
  {
    slug: "pr-link",
    title: "PrLink",
    text: "PrLink",
    file: "task/links.tsx",
    use: { PrLinkUse },
    sheets: LINKS,
    samples: [
      {
        name: "States",
        draw: () => (
          <Row>
            {["green", "red", "pending", ""].map((checks) => (
              <Named key={checks} name={checks ? `checks ${checks}` : "no checks"}>
                <PrLink pr={s.pr(384, checks)} />
              </Named>
            ))}
            <Named name="merged, delivered">
              <PrLink pr={s.mergedPr(377)} />
            </Named>
            <Named name="merged into another task's">
              <PrLink pr={s.mergedPr(361, "HB-198")} />
            </Named>
            <Named name="merged into a branch no task owns">
              <PrLink pr={s.mergedPr(362, "stage")} />
            </Named>
            <Named name="merged, not known where to">
              <PrLink pr={s.pr(377, "", "merged")} />
            </Named>
            <Named name="closed">
              <PrLink pr={s.pr(377, "", "closed")} />
            </Named>
            <Named name="draft">
              <PrLink pr={{ ...s.pr(390), draft: true }} />
            </Named>
            <Named name="on GitLab">
              <PrLink pr={{ url: s.gitlabMr, state: "open", checks: "green" }} />
            </Named>
            <Named name="no address">
              <PrLink pr={{ number: 391 }} />
            </Named>
            <Named name="hover">
              <As state="hover">
                <PrLink pr={s.pr(384, "green")} />
              </As>
            </Named>
          </Row>
        ),
      },
    ],
  },
  {
    slug: "external-link",
    title: "ExternalLink",
    text: "ExternalLink",
    file: "task/links.tsx",
    use: { ExternalLinkUse },
    sheets: LINKS,
    samples: [
      {
        name: "To a task's tracker (TrackerLink)",
        draw: () => (
          <Row>
            {["https://www.notion.so/acme/harbor", "https://linear.app/acme/issue/HB-1", "https://github.com/acme/harbor/issues/42", "https://tasks.acme.dev/HB-1"].map((url) => (
              <TrackerLink key={url} task={{ id: "HB-1", url }} />
            ))}
          </Row>
        ),
      },
      { name: "Compact", draw: () => <TrackerLink task={mine.task!} compact /> },
      { name: "In a text", draw: () => <Document text={LINKED} /> },
      { name: "Hover", draw: () => <As state="hover"><ExternalLink href="http://localhost:3221" icon="server" name="localhost:3221" /></As> },
    ],
  },
  {
    slug: "steps",
    title: "Steps",
    text: "Steps",
    file: "task/Steps.tsx",
    use: { StepsUse },
    sheets: ["kit/tone.css", "task/steps.css"],
    samples: [
      { name: "An agent's, in its second round and part", draw: () => <Steps progress={s.progress({ step: "reviewed", round: 2, part: 2, mover: "agent" })} /> },
      { name: "Blocked", draw: () => <Steps progress={blocked.progress} /> },
      { name: "Not compared with the latest commit", draw: () => <Steps progress={s.progress({ step: "reviewed", guessed: true, mover: "person", who: "Mara" })} /> },
      { name: "Done", draw: () => <Steps progress={done.progress} /> },
      { name: "Wide, done", draw: () => <Steps progress={done.progress} wide /> },
      { name: "Wide, with dates", draw: () => <Steps progress={mine.progress} wide dates={{ idea: "18 Dec", planned: "21 Dec", built: "Now" }} /> },
    ],
  },
  {
    slug: "mover",
    title: "Mover",
    text: "Mover",
    file: "task/Mover.tsx",
    use: { MoverUse },
    sheets: ["kit/tone.css", "task/mover.css"],
    samples: [
      { name: "An agent", draw: () => <Mover progress={agents.progress!} project={s.P} /> },
      { name: "f10, at a step of its own", draw: () => <Mover progress={s.testing} project={s.P} /> },
      { name: "f10, at a slow one", draw: () => <Mover progress={s.slowCi} project={s.P} /> },
      { name: "Someone else", draw: () => <Mover progress={other.progress!} project={s.P} /> },
      { name: "Blocked by a task", draw: () => <Mover progress={blocked.progress!} project={s.P} /> },
      { name: "The move alone (MoveLine)", draw: () => <MoveLine progress={mine.progress!} project={s.P} /> },
    ],
  },
  {
    slug: "task-row",
    title: "TaskRow",
    text: "TaskRow",
    file: "task/TaskRow.tsx",
    use: { TaskRowUse },
    sheets: ["kit/tone.css", "task/row.css", ...LINKS],
    samples: [
      { name: "Hover", draw: () => <As state="hover" of=".f-row">{row(mine)()}</As> },
      {
        name: "Facts under the move, and its edit",
        draw: () => (
          <ul class="f-tasks">
            <TaskRow
              item={mine}
              project={s.P}
              lines={[{ text: "After HB-207" }, { text: "Closes in 25 min: must land before 07:00", tone: "warn" }, { text: "Deploys alone", tone: "text" }]}
              onEdit={() => {}}
            />
          </ul>
        ),
      },
      {
        name: "One, two and three lines, with a request and without",
        draw: () => (
          <ul class="f-tasks">
            {[
              { task: s.ref("HB-233", "One line"), progress: s.progress({ step: "idea" }) },
              { ...mine, progress: s.progress({ step: "built", mover: "blocked", move: "waiting for the open requests of HB-207, HB-219" }) },
              { task: s.ref("HB-240", "Merged into the task it waits for"), pr: s.mergedPr(361, "HB-198"), progress: s.progress({ step: "ready", move: "ships with HB-198" }) },
              { ...blocked, lines: [{ text: "Missed its time: before 07:00", tone: "warn" as const }] },
            ].map((t) => (
              <TaskRow key={t.task!.id} item={t} project={s.P} lines={"lines" in t ? t.lines : []} action={<Button>Review</Button>} onEdit={() => {}} />
            ))}
          </ul>
        ),
      },
      { name: "An agent's", draw: row(agents) },
      { name: "A request that names no task", draw: row(noTask) },
      { name: "Done", draw: row(done) },
      { name: "Long text", draw: row(long) },
    ],
  },
  {
    slug: "task-list",
    title: "TaskList",
    text: "TaskList",
    file: "task/TaskList.tsx",
    use: { TaskListUse },
    sheets: ["task/tasklist.css", "task/row.css"],
    samples: [
      { name: "One list, in the order given", draw: () => <TaskList project={s.P} tasks={s.items.slice(0, 4)} flat /> },
      { name: "With a bundle under its lead", draw: () => <TaskList project={s.P} tasks={[blocked]}>{() => <Bundle members={s.members} project={s.P} />}</TaskList> },
    ],
  },
  {
    slug: "bundle",
    title: "Bundle",
    text: "Bundle",
    file: "task/Bundle.tsx",
    use: { BundleUse },
    sheets: ["task/bundle.css", "task/row.css", "task/signoff.css"],
    samples: [
      { name: "Folded, read only", draw: () => <Bundle members={s.members} project={s.P} /> },
      { name: "Open, read only", draw: () => <Bundle members={s.members} project={s.P} open /> },
    ],
  },
  {
    slug: "sign-off",
    title: "SignOff",
    text: "SignOff",
    file: "task/SignOff.tsx",
    use: { SignOffUse },
    sheets: ["task/signoff.css"],
    samples: [
      { name: "Given", draw: () => <SignOff task="HB-198" signOff={s.members[0].signOff} actions={bundling} /> },
      { name: "Nobody is asked. The name nobody is refused", draw: () => <SignOff task="HB-220" actions={bundling} /> },
      { name: "In a row, where nobody is asked", draw: () => <SignOff task="HB-220" actions={bundling} row /> },
      { name: "Read only", draw: () => <SignOff task="HB-219" signOff={s.members[1].signOff} /> },
    ],
  },
  {
    slug: "task-header",
    title: "TaskHeader",
    text: "TaskHeader",
    file: "task/TaskHeader.tsx",
    use: { TaskHeaderUse },
    sheets: ["task/taskheader.css", "task/steps.css"],
    samples: [
      { name: "No title and no request known", draw: () => <TaskHeader task={{ id: "HB-999" }} back={{ href: "/home", label: "Back to Home" }} servers={[]} /> },
      { name: "Long text", draw: () => <TaskHeader task={long.task!} back={{ href: "/home", label: "Back to Home" }} pr={long.pr} servers={[]} progress={long.progress} /> },
    ],
  },
  { slug: "file-list", title: "FileList", text: "FileList", file: "task/FileList.tsx", use: { FileListUse }, sheets: ["kit/tone.css", "task/rows.css"] },
  {
    slug: "artifact-list",
    title: "ArtifactList",
    text: "ArtifactList",
    file: "records/ArtifactList.tsx",
    use: { ArtifactListUse },
    sheets: ["kit/tone.css", "task/rows.css", "task/tasklist.css", "records/artifactlist.css"],
    samples: [{ name: "More to show", draw: () => <ArtifactList files={s.artifacts.slice(0, 7)} noteOf={() => undefined} whole={false} project={s.P} /> }],
  },
  { slug: "demo-cards", title: "DemoCards", text: "DemoCards", file: "records/DemoCards.tsx", use: { DemoCardsUse }, sheets: ["records/democards.css"] },
  {
    slug: "verdict",
    title: "Verdict",
    text: "Verdict",
    file: "task/Verdict.tsx",
    use: { VerdictUse },
    sheets: ["kit/tone.css", "task/rows.css"],
    samples: [
      { name: "Every word", draw: () => <>{["proceed", "proceed with changes", "rethink", "stop"].map((verdict) => <Verdict key={verdict} verdict={{ ...s.verdicts[1], verdict }} />)}</> },
      { name: "The last, with the ones before it", draw: () => <Verdicts verdicts={s.verdicts} href={() => "/artifact"} /> },
      { name: "Not readable", draw: () => <Verdict verdict={{ ...s.verdicts[1], verdict: "", reason: "" }} href="/artifact" /> },
    ],
  },
  {
    slug: "open-row",
    title: "OpenRow",
    text: "OpenRow",
    file: "task/OpenRow.tsx",
    use: { OpenRowUse },
    sheets: ["kit/tone.css", "task/openrow.css", "task/rows.css"],
    samples: [
      {
        name: "It became a task",
        draw: () => (
          <ul class="f-rows">
            <OpenRow word="Fixed" tone="f-ok" title="Two helpers format a time" links={[<TaskLink key="t" task={mine.task!} project={s.P} inline />]}>
              <p>What the report says of it, in full.</p>
            </OpenRow>
          </ul>
        ),
      },
      {
        name: "Long text, and nothing but a severity",
        draw: () => (
          <ul class="f-rows">
            <OpenRow word="Low" tone="f-muted" title={long.task!.title ?? ""}>
              <p>What the report says of it, in full.</p>
            </OpenRow>
          </ul>
        ),
      },
    ],
  },
];
