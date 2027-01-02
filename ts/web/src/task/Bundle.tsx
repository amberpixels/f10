import { useState } from "preact/hooks";

import type { BundleMember, Progress } from "../../../gen/f10/v1/board_pb";
import { useAction } from "../action";
import { Button } from "../kit/Button";
import { Field } from "../kit/Field";
import { Fold } from "../kit/Fold";
import { Notice } from "../kit/Notice";
import "./bundle.css";
import { RowLinks, TaskLink } from "./links";
import { GuessNote, MoveLine } from "./Mover";
import "./row.css";
import { SignOff, type SignOffActions } from "./SignOff";
import { Steps } from "./Steps";

/** What a person can do to a bundle and its sign-offs. */
export type BundleActions = SignOffActions & {
  /** add records a task as shipping with the bundle. It is unset on a task shipped alone. */
  add?: (task: string) => Promise<unknown>;
};

/**
 * bundleSummary counts a bundle's tasks and where their sign-offs stand, such
 * as "11 tasks ship together: 9 accepted, 2 waiting". With nobody to accept
 * anything it is the count alone.
 */
export function bundleSummary(members: BundleMember[]): string {
  const asked = members.filter((m) => m.signOff?.who);
  const accepted = asked.filter((m) => m.signOff?.given).length;
  const waiting = asked.length - accepted;
  const parts = [accepted > 0 ? `${accepted} accepted` : "", waiting > 0 ? `${waiting} waiting` : ""].filter(Boolean);
  const count = `${members.length} tasks ship together`;
  return parts.length > 0 ? `${count}: ${parts.join(", ")}` : count;
}

function AddMember({ add }: { add: (task: string) => Promise<unknown> }) {
  const a = useAction();
  const [task, setTask] = useState("");
  return (
    <form
      class="add"
      onSubmit={(e) => {
        e.preventDefault();
        const id = task.trim();
        if (!id) return;
        void a.run(async () => {
          await add(id);
          setTask("");
          return "";
        });
      }}
    >
      <Field label="Add a task to this bundle" value={task} placeholder="its id" onInput={setTask} />
      <Button type="submit" busy={a.busy} disabled={!task.trim()}>
        Add
      </Button>
      {a.error && (
        <Notice tone="bad" fix={a.error.fix}>
          {a.error.reason}
        </Notice>
      )}
    </form>
  );
}

/**
 * Bundle is the tasks one request delivers, in a fold: a row each, with its
 * own steps, its own sign-off and the request it came in as, if it had one.
 * It draws nothing for a task shipped alone.
 */
export function Bundle(props: { members: BundleMember[]; project: string; actions?: BundleActions; open?: boolean }) {
  const { members, project, actions } = props;
  if (members.length < 2) return null;
  // the heading says that these ship together, so only another move is news here
  const lead = members[0].task?.id.toUpperCase();
  const shipsHere = (p: Progress) => !!p.about?.shipsWith && p.about.shipsWith.toUpperCase() === lead;
  const signs = !!actions || members.some((m) => m.signOff?.who);
  return (
    <div class="f-bundle">
      <Fold summary={bundleSummary(members)} open={props.open}>
        <ul class="f-tasks">
          {members.map((m) => {
            const id = m.task?.id ?? "";
            return (
              <li key={id} class="f-row" data-member={id}>
                {m.task && (
                  <TaskLink task={m.task} project={project}>
                    {m.progress && !shipsHere(m.progress) && <MoveLine progress={m.progress} project={project} />}
                    <GuessNote progress={m.progress} />
                  </TaskLink>
                )}
                <Steps progress={m.progress} />
                <RowLinks pr={m.pr} only="pr" />
                {signs && (
                  <span class="keys">
                    <SignOff task={id} signOff={m.signOff} actions={actions} row />
                  </span>
                )}
              </li>
            );
          })}
        </ul>
        {actions?.add && <AddMember add={actions.add} />}
      </Fold>
    </div>
  );
}
