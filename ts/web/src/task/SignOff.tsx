import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";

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
function signOffText(s?: SignOffMsg): string {
  if (!s?.who) return "";
  if (s.given) return `${s.viewer ? "You" : s.who} said OK`;
  return s.viewer ? "Needs your OK" : `Waiting for ${s.who}'s OK`;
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
      <Field label="Whose OK to wait for" name="who" defaultValue={props.who} placeholder="a name" required />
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
 * task nobody has to accept. In a row of a list, a task nobody has to accept
 * has its menu alone: a key on every row would read as a state.
 */
export function SignOff({ task, signOff, actions, row }: { task: string; signOff?: SignOffMsg; actions?: SignOffActions; row?: boolean }) {
  const a = useAction();
  const [naming, setNaming] = useState(false);
  const box = useRef<HTMLSpanElement>(null);
  // A draw can take away what holds the focus: the form, or a key the page's
  // next read replaces. The focus then goes to a key that is left.
  const inside = !!box.current?.contains(document.activeElement);
  useLayoutEffect(() => {
    if (!inside || naming || box.current?.contains(document.activeElement)) return;
    const key = box.current?.querySelector<HTMLElement>("[aria-haspopup]") ?? box.current?.querySelector("button");
    key?.focus();
  });

  const who = signOff?.who ?? "";
  const text = signOffText(signOff);
  if (!text && !actions) return null;
  const call = (f: () => Promise<unknown>) =>
    a.run(async () => {
      await f();
      return "";
    });
  const given = !!signOff?.given;
  // f10 asks nobody: the person answers elsewhere, and the reader records it here
  const words = !who ? "Wait for someone's OK" : given ? "Take back the OK" : signOff?.viewer ? "Say OK" : `${who} said OK`;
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
          save={(name) => void call(() => actions.needs(task, name)).then((taken) => taken && setNaming(false))}
          close={() => setNaming(false)}
        />
      )}
      {/* one key whatever it says, so that a new state changes its words and not the key */}
      {actions && !naming && (who || !row) && (
        <Button
          kind={who && !given ? undefined : "quiet"}
          busy={a.busy}
          aria-label={`${words}: ${task}`}
          onClick={() => (who ? void call(() => actions.give(task, !given)) : setNaming(true))}
        >
          {words}
        </Button>
      )}
      {actions && !naming && (who || row) && (
        <Menu
          label={who ? `Whose OK ${task} waits for` : `More for ${task}`}
          items={
            who
              ? [
                  { label: "Wait for someone else's OK", disabled: a.busy, onSelect: () => setNaming(true) },
                  { label: "Wait for nobody's OK", disabled: a.busy, onSelect: () => void call(() => actions.needs(task, "")) },
                ]
              : [{ label: "Wait for someone's OK", disabled: a.busy, onSelect: () => setNaming(true) }]
          }
        />
      )}
      {a.error && (
        <Notice tone="bad" fix={a.error.fix}>
          {a.error.reason}
        </Notice>
      )}
    </span>
  );
}
