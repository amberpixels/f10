import { useState } from "preact/hooks";

import type { BundleMember, SignOff } from "../../../gen/f10/v1/board_pb";
import { P } from "../api";
import { caller, can } from "../session";
import { api } from "../store";
import { Refused, useAction } from "./Actions";
import { Bar } from "./Bar";
import { PrLink, TaskLink } from "./common";

/** signOffText is a sign-off in a few words, "" for a task nobody has to accept. */
export function signOffText(s?: SignOff): string {
  if (!s?.who) return "";
  return s.given ? `accepted by ${s.who}` : `waits for ${s.who}`;
}

/**
 * membersSummary counts a bundle's tasks and where their sign-offs stand,
 * such as "11 tasks: 9 accepted, 2 waiting". A bundle nobody has to accept
 * anything of is its count alone.
 */
export function membersSummary(members: BundleMember[]): string {
  const asked = members.filter((m) => m.signOff?.who);
  const accepted = asked.filter((m) => m.signOff?.given).length;
  const waiting = asked.length - accepted;
  const parts = [accepted > 0 ? `${accepted} accepted` : "", waiting > 0 ? `${waiting} waiting` : ""].filter(Boolean);
  const count = `${members.length} ${members.length === 1 ? "task" : "tasks"}`;
  return parts.length > 0 ? `${count}: ${parts.join(", ")}` : count;
}

/** What a person can do to a bundle and its sign-offs. Each is one call, settled once the server took it. */
export type BundleActions = {
  /** give records that the person accepted the task, or takes that back. */
  give: (task: string, on: boolean) => Promise<unknown>;
  /** needs names who has to accept the task, "" for nobody. */
  needs: (task: string, who: string) => Promise<unknown>;
  /** add records a task as shipping with the bundle. It is unset on a task shipped alone. */
  add?: (task: string) => Promise<unknown>;
};

/**
 * bundleActions is those calls in project, undefined where the caller may
 * not make them. lead is the bundle a task is added to, "" for none. done
 * runs after each call, so the page reads itself again.
 */
export function bundleActions(project: string, lead: string, done: () => void): BundleActions | undefined {
  const c = caller.value;
  if (!can(c, P.signOff)) return undefined;
  const then = <T,>(p: Promise<T>) =>
    p.then((r) => {
      done();
      return r;
    });
  return {
    give: (task, on) => then(api.bundle.signOff({ project, task, change: { case: "given", value: on } })),
    needs: (task, who) => then(api.bundle.signOff({ project, task, change: { case: "needs", value: who } })),
    add:
      lead && can(c, P.editBundle)
        ? (task) => then(api.bundle.editBundle({ project, lead, change: { case: "add", value: task } }))
        : undefined,
  };
}

/**
 * SignOffLine is who has to accept a task and whether they did, with the
 * tick that records it and a small form to name the person. With no actions
 * it only says where the sign-off stands, and nothing for a task with none.
 */
export function SignOffLine({ task, signOff, actions }: { task: string; signOff?: SignOff; actions?: BundleActions }) {
  const a = useAction();
  const who = signOff?.who ?? "";
  const text = signOffText(signOff);
  if (!text && !actions) return null;
  const call = (f: () => Promise<unknown>) =>
    void a.run(async () => {
      await f();
      return "";
    });
  return (
    <span class="signoff" data-signoff={who ? (signOff?.given ? "given" : "owed") : "none"}>
      {text && <span class={`tag signoff-${signOff?.given ? "given" : "owed"}`}>{text}</span>}
      {actions && who && !signOff?.given && (
        <button class="link" disabled={a.busy} aria-label={`Mark ${task} accepted by ${who}`} onClick={() => call(() => actions.give(task, true))}>
          ✓ Accepted
        </button>
      )}
      {actions && who && signOff?.given && (
        <button class="link" disabled={a.busy} aria-label={`Take back the acceptance of ${task}`} onClick={() => call(() => actions.give(task, false))}>
          Take back
        </button>
      )}
      {actions && (
        <details class="signoff-who">
          <summary>{who ? "Who accepts it" : "Needs a sign-off"}</summary>
          <form
            onSubmit={(e) => {
              e.preventDefault();
              const name = String(new FormData(e.target as HTMLFormElement).get("who") ?? "").trim();
              if (name && name !== who) call(() => actions.needs(task, name));
            }}
          >
            <label class="inline">
              Who has to accept it
              <input name="who" value={who} placeholder="a name" />
            </label>
            <button type="submit" disabled={a.busy}>
              Save
            </button>
            {who && (
              <button type="button" class="link" disabled={a.busy} onClick={() => call(() => actions.needs(task, ""))}>
                Nobody has to
              </button>
            )}
          </form>
        </details>
      )}
      <Refused error={a.error} />
    </span>
  );
}

function AddMember({ add }: { add: (task: string) => Promise<unknown> }) {
  const a = useAction();
  const [task, setTask] = useState("");
  return (
    <form
      class="bundle-add"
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
      <label class="inline">
        Add a task to this bundle
        <input value={task} placeholder="its id" onInput={(e) => setTask((e.target as HTMLInputElement).value)} />
      </label>
      <button type="submit" disabled={a.busy || !task.trim()}>
        Add
      </button>
      <Refused error={a.error} />
    </form>
  );
}

/**
 * Members is a bundle opened to its tasks: one line that counts them and
 * their sign-offs, then a row per member with its own bar and sign-off. A
 * member that came in as a request of its own names that request. It draws
 * nothing for a task shipped alone.
 */
export function Members(props: { members: BundleMember[]; project: string; actions?: BundleActions; open?: boolean }) {
  const { members, project, actions } = props;
  if (members.length < 2) return null;
  return (
    <details class="bundle" open={props.open}>
      <summary>{membersSummary(members)}</summary>
      <ul class="list bundle-members">
        {members.map((m) => {
          const id = m.task?.id ?? "";
          return (
            <li key={id} class="bundle-member" data-member={id}>
              <div class="bundle-member-head">
                {m.task && <TaskLink task={m.task} project={project} />}
                {m.pr && (
                  <span class="small muted">
                    {" "}
                    merged in as <PrLink pr={m.pr} project={project} />
                  </span>
                )}{" "}
                <SignOffLine task={id} signOff={m.signOff} actions={actions} />
              </div>
              <Bar progress={m.progress} project={project} />
            </li>
          );
        })}
      </ul>
      {actions?.add && <AddMember add={actions.add} />}
    </details>
  );
}
