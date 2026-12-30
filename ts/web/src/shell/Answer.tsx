import type { ComponentChildren } from "preact";
import { useEffect, useRef } from "preact/hooks";

import type { Refusal } from "../api";
import { Button } from "../kit/Button";
import { Notice } from "../kit/Notice";
import { MoveText, TaskLink } from "../task/links";
import { notesOf, type Reply, startReply, upperIds } from "./start";

/** Answer holds what the calls of a panel's form answered, and brings it into sight. */
export function Answer({ children }: { children: ComponentChildren }) {
  const box = useRef<HTMLDivElement>(null);
  const parts = useRef(0);
  useEffect(() => {
    // each step adds its own part, and a render without a new one moves nothing
    const now = box.current?.childElementCount ?? 0;
    if (now > parts.current) box.current?.lastElementChild?.scrollIntoView?.({ block: "nearest" });
    parts.current = now;
  });
  return (
    <div ref={box} class="f-answer">
      {children}
    </div>
  );
}

/** Refused is a call that was turned down. what names the step when the others went through. */
export function Refused(props: { why: Refusal; what?: string; again?: () => void; busy?: boolean }) {
  return (
    <Notice
      tone="bad"
      fix={props.why.fix}
      action={
        props.again && (
          <Button busy={props.busy} onClick={props.again}>
            Try again
          </Button>
        )
      }
    >
      {props.what} {props.why.reason}
    </Notice>
  );
}

/** Notes is what the daemon said beside an answer, in its own words. */
export function Notes({ list, project }: { list: string[]; project: string }) {
  if (list.length === 0) return null;
  return (
    <Notice tone="warn">
      <span class="lines">
        <MoveText text={list.join("\n")} project={project} />
      </span>
    </Notice>
  );
}

export type StartAnswer = { reply: Reply & { printed?: { stdout: string; stderr: string } }; typed: string };

/** StartSaid is what a start did: its batch with each task as a link, or the one task it opened. */
export function StartSaid({ answer, project }: { answer: StartAnswer; project: string }) {
  const { reply } = answer;
  const typed = upperIds(answer.typed);
  const said = startReply(reply, typed);
  return (
    <>
      <Notice tone="ok">
        {said ? (
          <MoveText text={reply.attached ? `${said}: ${typed}` : said} project={project} />
        ) : (
          <>
            Started <TaskLink task={{ id: reply.task }} project={project} inline opens="page" /> on {reply.branch}
          </>
        )}
      </Notice>
      <Notes list={notesOf(reply.printed, !said)} project={project} />
    </>
  );
}
