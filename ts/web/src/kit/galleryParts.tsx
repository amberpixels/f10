import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { timestampFromMs } from "@bufbuild/protobuf/wkt";
import { useState } from "preact/hooks";

import { BundleMemberSchema, ProgressSchema, SignOffSchema } from "../../../gen/f10/v1/board_pb";
import { OutsideServerSchema, ServiceRunSchema, ServiceState } from "../../../gen/f10/v1/services_pb";
import { TaskRefSchema } from "../../../gen/f10/v1/tasks_pb";
import { OutsideRow, ServerRow } from "../services/ServerRow";
import { Bundle, type BundleActions } from "../task/Bundle";
import { ExternalLink, PrLink, TaskLink, TrackerLink } from "../task/links";
import { Mover } from "../task/Mover";
import { OpenRow } from "../task/OpenRow";
import { SignOff } from "../task/SignOff";
import { TaskList } from "../task/TaskList";
import { type TaskItem, TaskRow } from "../task/TaskRow";
import { Steps } from "../task/Steps";
import { Button, Count, EmptyState, Facts, Log, Notice, Panel, Table, Tag } from ".";

type Init = Parameters<typeof create<typeof ProgressSchema>>[1];

const P = "github.com/acme/harbor";
const hub = (n: number) => `https://github.com/acme/harbor/pull/${n}`;
const lab = "https://gitlab.com/acme/harbor/-/merge_requests/92";
const notion = "https://www.notion.so/acme/harbor";
const p = (o: Init) => create(ProgressSchema, o);
const you = (step: string, move: string) => p({ step, mover: "person", viewer: true, move });
const ref = (id: string, title: string, url = notion) => create(TaskRefSchema, { id, title, url });

const min = (n: number) => timestampFromMs(Date.now() - n * 60_000);
const server = (service: string, state: ServiceState, o: MessageInitShape<typeof ServiceRunSchema> = {}) =>
  create(ServiceRunSchema, { service, state, task: ref("HB-221", ""), declared: true, run: service, startedBy: "agent", startedAt: min(120), stateAt: min(4), ...o });
const servers = [
  server("web", ServiceState.READY, { port: 3221, url: "http://localhost:3221", startedBy: "person" }),
  server("api", ServiceState.STARTING, { port: 4221, url: "http://localhost:4221", startedBy: "dashboard" }),
  server("worker", ServiceState.EXITED, { exitCode: 1 }),
  server("seed", ServiceState.EXITED, { exitCode: 0 }),
  server("docs", ServiceState.STOPPED, { port: 5221, note: "node (pid 4242) still listens on port 5221" }),
  server("mail", ServiceState.GONE, { declared: false }),
  server("assets", ServiceState.NOT_STARTED, { run: "", port: 6221 }),
  server("postgres", ServiceState.READY, { task: undefined, port: 5432, url: "http://localhost:5432" }),
];

const tasks: TaskItem[] = [
  { task: ref("HB-221", "Timetable tab that shows the delays of each sailing"), pr: { number: 386, url: hub(386), state: "open", checks: "green" }, progress: you("built", "review it again: 1 commit came after the review") },
  { task: ref("HARBOR-12345", "A long id, and a title long enough to need a second line in every width but the widest of them all"), pr: { number: 352, url: hub(352), state: "open", checks: "red" }, progress: you("built", "it conflicts with main, and an agent can settle that") },
  { task: ref("HB-219", "Reopened tickets keep their first finish date"), pr: { number: 384, url: hub(384), state: "open", checks: "pending" }, progress: p({ step: "reviewed", round: 2, mover: "agent", move: "fixing 2 review findings" }) },
  { task: ref("HB-207", "Mask customer data in the dev database"), pr: { number: 379, url: hub(379), state: "open", checks: "green" }, progress: p({ step: "reviewed", mover: "person", who: "Mara", move: "approve it" }) },
  { task: ref("HB-198", "Fare editor: one control kit for every field", ""), progress: p({ step: "planned", mover: "blocked", move: "waiting on HB-207" }) },
  { title: "A request that names no task", pr: { number: 351, url: hub(351), state: "open" } },
  { task: ref("HB-175", "Replace fare sections with rules per route type"), pr: { number: 350, url: hub(350), state: "merged" }, progress: p({ step: "done" }) },
];

const members = [
  create(BundleMemberSchema, { task: ref("HB-198", "Fare editor: one control kit for every field"), progress: p({ step: "reviewed", round: 2, mover: "agent" }), signOff: create(SignOffSchema, { who: "Mara", given: true }) }),
  create(BundleMemberSchema, { task: ref("HB-219", "Reopened tickets keep their first finish date"), progress: p({ step: "built", move: "ships with HB-198" }), signOff: create(SignOffSchema, { who: "You", viewer: true }), pr: { number: 361, url: hub(361), state: "merged" } }),
  create(BundleMemberSchema, { task: ref("HB-220", "A member nobody has to accept"), progress: p({ step: "ready" }) }),
];

const log = Array.from({ length: 40 }, (_, i) => `GET /timetable?week=${i} 200 in ${10 + i}ms`).join("\n");

/** Every part that shows a task, and the plain ones, in every state. */
export function Parts() {
  const [said, say] = useState("Nothing yet");
  const [lines, setLines] = useState(log);
  const actions: BundleActions = {
    give: async (task, on) => say(`give ${task} ${on}`),
    needs: async (task, who) => {
      if (who === "nobody") throw new Error("nobody is not a person\nfix: Write a name.");
      say(`needs ${task} "${who}"`);
    },
    add: async (task) => say(`add ${task}`),
  };
  return (
    <>
      <h1>Parts that show a task</h1>
      <p role="status" id="part-said">
        {said}
      </p>
      <section>
        <h2>Links</h2>
        <TaskLink task={tasks[0].task!} project={P} />
        <div class="g-flow">
          <TrackerLink task={{ id: "HB-1", url: notion }} />
          <TrackerLink task={{ id: "HB-1", url: "https://linear.app/acme/issue/HB-1" }} />
          <TrackerLink task={{ id: "HB-1", url: "https://github.com/acme/harbor/issues/42" }} />
          <TrackerLink task={{ id: "HB-1", url: "https://tasks.acme.dev/HB-1" }} />
          <TrackerLink task={{ id: "HB-1", url: notion }} compact />
          <ExternalLink href="http://localhost:3221" icon="server" name="localhost:3221" />
        </div>
        <div class="g-flow">
          {["green", "red", "pending"].map((checks, i) => (
            <PrLink key={checks} pr={{ number: 384 + i, url: hub(384 + i), state: "open", checks }} />
          ))}
          <PrLink pr={{ url: lab, state: "open", checks: "green" }} />
          <PrLink pr={{ number: 377, url: hub(377), state: "merged" }} />
          <PrLink pr={{ number: 378, url: hub(378), state: "closed" }} />
          <PrLink pr={{ number: 390, url: hub(390), state: "open", draft: true }} />
          <PrLink pr={{ number: 391 }} />
        </div>
      </section>
      <section>
        <h2>Steps and moves</h2>
        <div class="g-flow">
          <Steps progress={you("built", "")} />
          <Steps progress={p({ step: "reviewed", round: 2, part: 2, mover: "agent" })} />
          <Steps progress={p({ step: "planned", mover: "blocked" })} />
          <Steps progress={p({ step: "reviewed", guessed: true, mover: "person", who: "Mara" })} />
          <Steps progress={p({ step: "done" })} />
        </div>
        <Steps progress={you("built", "")} wide dates={{ idea: "18 Dec", planned: "21 Dec", built: "Now" }} />
        {tasks.slice(0, 5).map((t) => (
          <Mover key={t.task!.id} progress={t.progress!} project={P} />
        ))}
      </section>
      <section>
        <h2>Tasks</h2>
        <TaskList
          project={P}
          tasks={tasks}
          action={(t) => t.progress?.viewer && <Button onClick={() => say(`review ${t.task!.id}`)}>Review again</Button>}
          onEdit={(t) => (t.progress?.viewer ? () => say(`edit ${t.task!.id}`) : undefined)}
          lines={(t) =>
            t === tasks[0]
              ? [{ text: "After HB-207, Mask customer data in the dev database" }, { text: "Closes in 25 min: must land before 07:00", tone: "warn" }, { text: "Must be done today", tone: "text" }]
              : []
          }
          children={(t) => t === tasks[1] && <Bundle members={members} project={P} actions={actions} open />}
        />
        <ul class="f-tasks">
          <TaskRow item={tasks[0]} project={P} />
        </ul>
        <Bundle members={members} project={P} />
        <SignOff task="HB-1" signOff={members[1].signOff} />
        <SignOff task="HB-2" actions={actions} />
      </section>
      <section>
        <h2>Servers</h2>
        <ul class="f-servers">
          {servers.map((r) => (
            <ServerRow key={r.service} run={r} project={P} changed={() => {}} log={{ open: r.service === "worker", toggle: () => say(`log of ${r.service}`) }} alone />
          ))}
          <OutsideRow server={create(OutsideServerSchema, { command: "node", pid: 4211, dir: "/code/harbor", port: 5173, url: "http://localhost:5173" })} project={P} />
        </ul>
      </section>
      <section>
        <h2>Facts and feedback</h2>
        <div class="g-flow">
          <Tag tone="ok" icon="check">
            In today
          </Tag>
          <Tag tone="you">You have to accept it</Tag>
          <Tag tone="warn">Read 2h ago</Tag>
          <Tag tone="bad">Closed unmerged</Tag>
          <Tag>High</Tag>
          <Count n={3} label="tasks" />
          <Count n={1} label="agent waits for you" you />
        </div>
        <Facts rows={[["Priority", "High"], ["Status", "In progress, in Notion"], ["Deploy", "Before 04:00, Lisbon time"], ["Size", ""]]} />
        <Table
          label="Batches"
          columns={[{ key: "id", label: "Batch" }, { key: "state", label: "State" }, { key: "n", label: "Tasks", num: true }]}
          rows={[{ id: "FT-985", state: "Running", n: 10 }, { id: "FT-999", state: "Done", n: 1 }, { id: "FT-1000", state: "Halted", n: 4 }]}
        />
        <Log label="Log of web" text={lines} />
        <div>
          <Button onClick={() => setLines((l) => `${l}\nGET /api/delays 200 in 12ms`)}>Add a line</Button>
        </div>
        <Notice>A standup is asking what comes next.</Notice>
        <Notice tone="ok">Merged as 4ff1d34.</Notice>
        <Notice tone="warn">GitHub is rate limited until 14:20. Showing what it said 12 min ago.</Notice>
        <Notice tone="bad" fix="Run the finish in a terminal." action={<Button>Try again</Button>}>
          This finish has questions the page cannot answer.
        </Notice>
        <ul class="f-rows">
          <OpenRow word="Verified" tone="f-warn" title="A cancelled sailing counts as on time" brief="B1, high severity" where="delays.go:88, board.go:12-40" links={[<TaskLink key="t" task={{ id: "HB-221" }} project={P} inline />]}>
            <p>What the report says of it, in full.</p>
          </OpenRow>
          <OpenRow word="Low" tone="f-muted" title="Two helpers format a time, and a title long enough to need a second line on a phone">
            <p>What the report says of it, in full.</p>
          </OpenRow>
        </ul>
        <Panel>A panel is one thing on a surface of its own.</Panel>
        <Panel tab="Your answer is needed">The one that needs you has the yellow tab.</Panel>
        <EmptyState title="Nothing waits for you" action={<Button>Add a task</Button>}>
          An agent's question shows here.
        </EmptyState>
      </section>
    </>
  );
}
