import { useEffect, useRef } from "preact/hooks";

import type { Ask } from "../../../gen/agents/v1/asks_pb";
import { Button } from "../kit/Button";
import { Notice } from "../kit/Notice";
import { openAsks } from "../store";
import { cap } from "../task/progress";
import { AskCard } from "./AskCard";
import { askKey, forget, lostDrafts, useDrafts } from "./drafts";

/** LostDrafts says which answers were not sent because their ask closed, where no card is left to say it. */
export function LostDrafts({ of }: { of: (a: Ask) => boolean }) {
  return (
    <>
      {lostDrafts(of).map(({ ask, text, wrote, failed }) => (
        <Notice
          key={askKey(ask)}
          tone={failed ? "bad" : "warn"}
          fix={wrote && `You wrote: ${wrote}`}
          action={<Button onClick={() => forget(ask)}>Dismiss</Button>}
        >
          {ask.labels.task || cap(ask.labels.run ?? "") || ask.agent}: {text}
        </Notice>
      ))}
    </>
  );
}

const FIELD = "input:not(:disabled), textarea:not(:disabled), button";

/** AskCards is the open asks of() picks, for a page that draws asks and nothing else that holds text. */
export function AskCards({ of }: { of: (a: Ask) => boolean }) {
  useDrafts();
  const box = useRef<HTMLDivElement>(null);
  const asks = (openAsks.value ?? []).filter(of);
  const keys = asks.map(askKey);

  // when the card that held the focus goes, the next one takes it, or the page's title
  const held = useRef("");
  const before = useRef<string[]>([]);
  useEffect(() => {
    const at = before.current.indexOf(held.current);
    before.current = keys;
    if (!held.current || keys.includes(held.current)) return;
    held.current = "";
    if (document.activeElement && document.activeElement !== document.body) return;
    const cards = box.current?.querySelectorAll("form") ?? [];
    const next = cards[Math.min(at, cards.length - 1)]?.querySelector<HTMLElement>(FIELD);
    (next ?? document.querySelector<HTMLElement>(".f-head h1"))?.focus();
  }, [keys.join("\n")]);

  return (
    <div
      ref={box}
      class="f-asks"
      onFocusCapture={(e) => {
        const form = (e.target as Element).closest("form");
        held.current = keys[[...(box.current?.querySelectorAll("form") ?? [])].indexOf(form as HTMLFormElement)] ?? "";
      }}
      onBlurCapture={(e) => {
        // a person moved the focus elsewhere. A field that was removed names no place it went to
        if (e.relatedTarget && !box.current?.contains(e.relatedTarget as Node)) held.current = "";
      }}
    >
      <LostDrafts of={of} />
      {asks.map((a) => (
        <AskCard key={askKey(a)} ask={a} />
      ))}
    </div>
  );
}
