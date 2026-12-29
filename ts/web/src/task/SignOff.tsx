import { useEffect, useRef, useState } from "preact/hooks";

import type { SignOff as SignOffMsg } from "../../../gen/f10/v1/board_pb";
import { useAction } from "../action";
import { Button } from "../kit/Button";
import { Field } from "../kit/Field";
import { Menu } from "../kit/Menu";
import { Notice } from "../kit/Notice";
import { Tag } from "../kit/Tag";
import "./signoff.css";

/** What a person can do to a sign-off. Each is one call, settled once the server took it. */
export type SignOffActions = {
  /** give records that the person accepted the task, or takes that back. */
  give: (task: string, on: boolean) => Promise<unknown>;
  /** needs names who has to accept the task, "" for nobody. */
  needs: (task: string, who: string) => Promise<unknown>;
};

/** signOffText is a sign-off in a few words, "" for a task nobody has to accept. */
export function signOffText(s?: SignOffMsg): string {
  if (!s?.who) return "";
  if (s.given) return `Accepted by ${s.viewer ? "you" : s.who}`;
  return s.viewer ? "You have to accept it" : `${s.who} has to accept it`;
}

/** WhoForm names the person. It saves on submit alone, so leaving a half-typed name records nothing. */
function WhoForm(props: { who: string; busy: boolean; save: (who: string) => void; close: () => void }) {
  const form = useRef<HTMLFormElement>(null);
  useEffect(() => form.current?.querySelector("input")?.focus(), []);
  return (
    <form
      ref={form}
      class="naming"
      onSubmit={(e) => {
        e.preventDefault();
        const name = String(new FormData(e.currentTarget).get("who") ?? "").trim();
        if (name && name !== props.who) props.save(name);
        else if (name) props.close();
      }}
      onKeyDown={(e) => {
        if (e.key !== "Escape") return;
        // the panel this may stand in stays open
        e.stopPropagation();
        props.close();
      }}
    >
      <Field label="Who has to accept it" name="who" defaultValue={props.who} placeholder="a name" required />
      <Button type="submit" busy={props.busy}>
        Save
      </Button>
      <Button kind="quiet" onClick={props.close}>
        Cancel
      </Button>
    </form>
  );
}

/**
 * SignOff is who has to accept a task and whether they did, with the key
 * that records it. With no actions it only says so, and says nothing for a
 * task nobody has to accept.
 */
export function SignOff({ task, signOff, actions }: { task: string; signOff?: SignOffMsg; actions?: SignOffActions }) {
  const a = useAction();
  const [naming, setNaming] = useState(false);
  const box = useRef<HTMLSpanElement>(null);
  // where the focus goes once a form or a busy key gave it up
  const back = useRef("");
  useEffect(() => {
    if (naming || a.busy || !back.current) return;
    const lost = !document.activeElement || document.activeElement === document.body;
    if (lost) box.current?.querySelector<HTMLElement>(back.current)?.focus();
    back.current = "";
  }, [naming, a.busy]);

  const who = signOff?.who ?? "";
  const text = signOffText(signOff);
  if (!text && !actions) return null;
  const call = (f: () => Promise<unknown>) => {
    back.current = "button";
    return a.run(async () => {
      await f();
      return "";
    });
  };
  const close = () => {
    back.current = who ? "[aria-haspopup]" : "button";
    setNaming(false);
  };
  const given = !!signOff?.given;
  return (
    <span class="f-signoff" data-signoff={who ? (given ? "given" : "owed") : "none"} ref={box}>
      {text && (
        <Tag tone={given ? "ok" : signOff?.viewer ? "you" : undefined} icon={given ? "check" : undefined}>
          {text}
        </Tag>
      )}
      {actions && naming && (
        <WhoForm
          who={who}
          busy={a.busy}
          save={(name) => void call(() => actions.needs(task, name)).then((taken) => taken && close())}
          close={close}
        />
      )}
      {actions && !naming && !who && (
        <Button kind="quiet" busy={a.busy} aria-label={`Ask someone to accept it: ${task}`} onClick={() => setNaming(true)}>
          Ask someone to accept it
        </Button>
      )}
      {actions && !naming && who && (
        <>
          <Button
            kind={given ? "quiet" : undefined}
            busy={a.busy}
            aria-label={given ? `Take back the acceptance of ${task}` : `Mark accepted: ${task}, by ${who}`}
            onClick={() => void call(() => actions.give(task, !given))}
          >
            {given ? "Take back" : "Mark accepted"}
          </Button>
          <Menu
            label={`Who accepts ${task}`}
            items={[
              { label: "Someone else has to accept it", onSelect: () => setNaming(true) },
              { label: "Nobody has to accept it", onSelect: () => void call(() => actions.needs(task, "")) },
            ]}
          />
        </>
      )}
      {a.error && (
        <Notice tone="bad" fix={a.error.fix}>
          {a.error.reason}
        </Notice>
      )}
    </span>
  );
}
