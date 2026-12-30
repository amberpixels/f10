import { useEffect, useRef, useState } from "preact/hooks";

import { PickState, PickWay, type Pick } from "../../../gen/f10/v1/day_pb";
import { message, notFound, P } from "../api";
import { longDate } from "../day";
import { KeyLink } from "../kit/Button";
import { EmptyState } from "../kit/EmptyState";
import { Notice } from "../kit/Notice";
import { Skeleton } from "../kit/Skeleton";
import { href } from "../router";
import { caller, can } from "../session";
import { api, rememberTitles } from "../store";
import { type Answer, Gone, StandupPick } from "../task/StandupPick";

/** How often an open pick is read again: it writes no row for the event stream to carry. */
const POLL_MS = 5000;

function remember(pick: Pick) {
  for (const p of pick.projects) {
    for (const t of p.tasks) {
      if (t.task) rememberTitles(t.checkout, [t.task]);
    }
  }
}

/**
 * PickView is the morning's pick at /pick: read on opening, and again at an
 * interval while the page is visible. An address with no id opens the newest
 * open pick, and stays on it. Once that one is closed, a newer pick is
 * offered as a link and never takes its place.
 */
export function PickView(props: { id: string }) {
  const [pick, setPick] = useState<Pick | null>(null);
  const shown = useRef<Pick | null>(null);
  const [gone, setGone] = useState(false);
  const [error, setError] = useState("");
  const [missing, setMissing] = useState(false);
  const [newer, setNewer] = useState("");

  const keep = (p: Pick) => {
    const was = shown.current;
    // a read that began before the answer can land after it
    if (was?.id === p.id && was.state !== PickState.OPEN && p.state === PickState.OPEN) return;
    remember(p);
    shown.current = p;
    setPick(p);
  };

  useEffect(() => {
    let left = false;
    shown.current = null;
    setPick(null);
    setGone(false);
    setMissing(false);
    setNewer("");

    const readShown = async () => {
      const id = props.id || shown.current?.id || "";
      try {
        const res = await api.day.getPick({ id });
        if (left) return;
        if (res.pick) keep(res.pick);
        setMissing(!res.pick);
        setGone(false);
      } catch (e) {
        if (left || !notFound(e)) throw e;
        setGone(true);
        return true;
      }
      return shown.current !== null && shown.current.state !== PickState.OPEN;
    };

    const read = async () => {
      try {
        const over = await readShown();
        const next = over && !props.id ? (await api.day.getPick({})).pick : undefined;
        if (left) return;
        setNewer(next && next.id !== shown.current?.id ? next.id : "");
        setError("");
      } catch (e) {
        if (!left) setError(message(e));
      }
    };
    void read();
    const t = setInterval(() => {
      if (document.visibilityState === "visible") void read();
    }, POLL_MS);
    return () => {
      left = true;
      clearInterval(t);
    };
  }, [props.id]);

  const answer: Answer | undefined =
    pick && can(caller.value, P.answerPick)
      ? async (picked, text) => {
          const res = await api.day.answerPick({ id: pick.id, picked, text, way: PickWay.PAGE });
          if (res.pick && res.pick.id === shown.current?.id) keep(res.pick);
        }
      : undefined;

  return (
    <div class="f-pickpage">
      <header>
        <h1>Standup</h1>
        {pick?.date && <p class="f-muted">{longDate(pick.date)}</p>}
      </header>
      {error && (
        <Notice tone="bad" fix={pick ? "This is the pick as last read." : undefined}>
          The pick was not read: {error}.
        </Notice>
      )}
      {newer && (
        <Notice>
          Another standup is asking what comes next. <a href={href("/pick", { id: newer })}>Open its pick</a>
        </Notice>
      )}
      {missing && (
        <EmptyState title="No standup is asking what comes next">
          <p>Run /f10:standup to be asked.</p>
        </EmptyState>
      )}
      {!pick && gone && <Gone />}
      {!pick && !error && !missing && !gone && <Skeleton of="tasks" ends={[]} />}
      {/* keyed by the pick, so another pick starts from its own ticks */}
      {pick && <StandupPick key={pick.id} pick={pick} gone={gone && pick.state === PickState.OPEN} onAnswer={answer} />}
    </div>
  );
}

/** PickLine is the Now page's way back to an open pick, drawn only while one is open. */
export function PickLine() {
  const [id, setId] = useState("");
  useEffect(() => {
    if (!can(caller.value, P.pick)) return;
    let gone = false;
    api.day
      .getPick({})
      .then((res) => !gone && setId(res.pick?.state === PickState.OPEN ? res.pick.id : ""))
      .catch(() => {});
    return () => {
      gone = true;
    };
  }, []);
  if (!id) return null;
  return (
    <Notice action={<KeyLink href={href("/pick", { id })}>Pick tasks</KeyLink>}>A standup is asking what comes next.</Notice>
  );
}
