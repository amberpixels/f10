import { useEffect, useRef, useState } from "preact/hooks";

import { type Beat, type GetRecordResponse, type Record as Saved, RecordKind } from "../../../gen/f10/v1/records_pb";
import { choice } from "../choice";
import { ago } from "../format";
import { Button, KeyLink } from "../kit/Button";
import { Fold } from "../kit/Fold";
import { Notice } from "../kit/Notice";
import { Segmented } from "../kit/Segmented";
import { Answering, type Ask, AskBox } from "../records/Asking";
import { RecordPage, untitled } from "../records/RecordPage";
import { RunPage } from "../records/RunPage";
import { doneCount, useExplainRuns } from "../records/runs";
import { useRecord } from "../records/useRecord";
import { movedWords, versionWords } from "../records/words";
import { hrefTo } from "../store";
import { useKeys } from "../shell/keys";
import { useTyped } from "../shell/surface";
import { Document, LinkedText } from "../task/Document";
import { TaskLink } from "../task/links";

/** How an explain is read, kept for the next one. */
export const readingWay = choice("f10.explain.way", [
  { value: "whole", label: "Whole" },
  { value: "beats", label: "By beats" },
]);

/** ExplainView is one saved explain. Another starts the page afresh, at its first beat. */
export function ExplainView({ run, ...props }: { project: string; name: string; run?: string }) {
  if (run && !props.name) return <RunPage key={`${props.project}\n${run}`} project={props.project} run={run} />;
  return <ExplainPage key={`${props.project}\n${props.name}`} {...props} />;
}

function ExplainPage({ project, name }: { project: string; name: string }) {
  const runs = useExplainRuns(project);
  const [typed, setTyped] = useState<Record<number, string>>({});
  useTyped(Object.values(typed).some((t) => t.trim()));
  const type = (n: number, text: string) => setTyped((was) => ({ ...was, [n]: text }));
  const read = useRecord(project, RecordKind.EXPLAIN, name, doneCount((runs.runs ?? []).filter((r) => r.question && r.record === name)));
  const r = read.got?.record;
  const title = r?.subject || name;
  return (
    <RecordPage
      read={read}
      back={{ filter: "explains", label: "Explains" }}
      project={project}
      title={title}
      facts={[
        ["Task", r?.task && <TaskLink task={{ id: r.task }} project={project} inline />],
        ["Asked", r?.asked && <LinkedText text={r.asked} />],
        ["Written", ago(r?.written)],
        ["Branch", r?.branch],
        ["The code", r && movedWords(r.moved) + (r.uncommitted ? ". It read work that no commit held" : "")],
      ]}
    >
      {read.got && <Versions versions={read.got.versions} open={read.got.record?.name ?? name} project={project} />}
      {read.got && <Reading got={read.got} title={title} ask={{ project, name, runs, typed, type }} />}
    </RecordPage>
  );
}

/** Versions links the earlier times an explain was written, and from one of them the newest. */
function Versions({ versions, open, project }: { versions: Saved[]; open: string; project: string }) {
  const [newest, ...before] = versions;
  if (!newest || before.length === 0) return null;
  const to = (r: Saved) => hrefTo(project, { page: "explain", name: r.name });
  return (
    <>
      {newest.name !== open && (
        <Notice action={<KeyLink href={to(newest)}>Open the newest</KeyLink>}>This is an earlier version. It was explained again since.</Notice>
      )}
      <Fold summary={`${before.length} earlier ${before.length === 1 ? "version" : "versions"}`}>
        <ul class="f-rows">
          {before.map((r) => (
            <li key={r.name}>{r.name === open ? <b>{versionWords(r)}, open now</b> : <a href={to(r)}>{versionWords(r)}</a>}</li>
          ))}
        </ul>
      </Fold>
    </>
  );
}

function Reading({ got, title, ask }: { got: GetRecordResponse; title: string; ask: Ask }) {
  const byBeats = readingWay.now.value === "beats";
  const next = useRef<HTMLDivElement>(null);
  const [picked, setPicked] = useState(0);
  // left on the switch, the first Enter would only press the switch again
  useEffect(() => {
    if (picked) next.current?.querySelector<HTMLElement>("button:last-of-type")?.focus();
  }, [picked]);

  if (got.beats.length === 0)
    return (
      <>
        <p class="f-small f-muted">It was saved before explains had beats, so it reads whole.</p>
        <Document text={untitled(got.text, title)} />
      </>
    );
  // a title of its own is part of the text
  const own = got.record?.title && got.record.title !== title ? `# ${got.record.title}\n\n` : "";
  const intro = own + got.intro;
  return (
    <>
      <div class="f-paces">
        <Segmented
          label="How to read it"
          options={readingWay.options}
          value={readingWay.now.value}
          onChange={(way) => {
            readingWay.set(way);
            if (way === "beats") setPicked((n) => n + 1);
          }}
        />
      </div>
      {intro && <Document text={intro} />}
      {byBeats ? (
        <Paced beats={got.beats} settled={got.settled} keys={next} ask={ask} />
      ) : (
        <div class="f-beats">
          {got.beats.map((b, i) => (
            <BeatPart key={i} beat={b} n={i + 1} ask={ask} />
          ))}
          <Settled text={got.settled} />
          <AskBox ask={ask} n={0} />
        </div>
      )}
    </>
  );
}

function BeatPart({ beat, n, paced, ask }: { beat: Beat; n: number; paced?: boolean; ask: Ask }) {
  return (
    <section class="f-beat" data-beat={n} tabIndex={paced ? -1 : undefined}>
      <Document text={beat.text} />
      {beat.questions.map((q, i) => (
        <div key={i} class="f-asked">
          <b>
            <span class="f-sr">Question: </span>
            <LinkedText text={q.question} />
          </b>
          <Document text={q.answer} />
        </div>
      ))}
      <Answering ask={ask} n={n} />
      <AskBox ask={ask} n={n} />
    </section>
  );
}

function Settled({ text }: { text: string }) {
  if (!text) return null;
  return (
    <section>
      <h2>What the questions settled</h2>
      <Document text={text} />
    </section>
  );
}

/** Paced shows the beats up to the one being read. Going on adds one under it and calls nobody. */
function Paced(props: { beats: Beat[]; settled: string; keys: { current: HTMLDivElement | null }; ask: Ask }) {
  const { beats, settled, keys, ask } = props;
  const [at, setAt] = useState(1);
  const list = useRef<HTMLDivElement>(null);
  const last = at === beats.length;
  const go = (by: number) => setAt((n) => Math.min(beats.length, Math.max(1, n + by)));
  useKeys([
    ...(last ? [] : [{ key: "ENTER", shown: "Enter or →", label: "Next beat", run: () => go(1) }]),
    ...(last ? [] : [{ key: "ARROWRIGHT", unlisted: true, label: "Next beat", run: () => go(1) }]),
    ...(at > 1 ? [{ key: "ARROWLEFT", shown: "←", label: "Back a beat", run: () => go(-1) }] : []),
  ]);

  const was = useRef(at);
  useEffect(() => {
    const on = at > was.current;
    if (at === was.current) return;
    was.current = at;
    const beat = list.current?.querySelector<HTMLElement>(`[data-beat="${at}"]`);
    const still = matchMedia("(prefers-reduced-motion: reduce)").matches;
    if (on) beat?.scrollIntoView({ block: "start", behavior: still ? "auto" : "smooth" });
    // the key that had the focus is gone, and the page would have it, or the title of the panel
    const had = document.activeElement;
    if (!had || had === document.body || had.matches(".f-drawer, .f-drawer > header h2")) beat?.focus({ preventScroll: true });
  }, [at]);

  return (
    <>
      <div ref={list} class="f-beats" aria-live="polite">
        {beats.slice(0, at).map((b, i) => (
          <BeatPart key={i} beat={b} n={i + 1} paced ask={ask} />
        ))}
        {last && <Settled text={settled} />}
        {last && <AskBox ask={ask} n={0} />}
      </div>
      <div ref={keys} class="f-paces go">
        <span class="at">
          {at} of {beats.length}
        </span>
        {at > 1 && <Button onClick={() => go(-1)}>Back</Button>}
        {!last && (
          <Button key="next" kind="primary" onClick={() => go(1)}>
            Next
          </Button>
        )}
      </div>
    </>
  );
}
