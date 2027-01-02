import { timestampMs } from "@bufbuild/protobuf/wkt";
import { useEffect, useRef, useState } from "preact/hooks";

import type { ArtifactNote, BrowsedArtifact } from "../../../gen/f10/v1/artifacts_pb";
import { message } from "../api";
import { Button } from "../kit/Button";
import { EmptyState } from "../kit/EmptyState";
import { Notice } from "../kit/Notice";
import { SearchField } from "../kit/SearchField";
import { Segmented } from "../kit/Segmented";
import { Skeleton } from "../kit/Skeleton";
import type { Filter } from "../places";
import { ArtifactList, idOf } from "../records/ArtifactList";
import { AuditRuns } from "../records/AuditRuns";
import { DemoCards } from "../records/DemoCards";
import { RunRows } from "../records/RunRows";
import { doneCount, shownRuns, useExplainRuns } from "../records/runs";
import { navigate, rename } from "../router";
import { useFind } from "../shell/keys";
import { PageFrame } from "../shell/PageFrame";
import { canOpen, openPanel } from "../shell/panels";
import { api, hrefTo, rememberTitles } from "../store";
import "./artifacts.css";

/** Each filter's name, what the daemon calls it, and the words for a project with nothing in it. */
const FILTERS: { value: Filter | ""; label: string; asks: string; empty: string; fill: string }[] = [
  { value: "", label: "All", asks: "", empty: "Nothing is written down yet", fill: "Plans, reviews and demos show up here as tasks are worked on." },
  { value: "demos", label: "Demos", asks: "demo", empty: "No demo is saved yet", fill: "Use /f10:demo in an agent." },
  { value: "plans", label: "Plans", asks: "plan", empty: "No plan is saved yet", fill: "Start a task, or use /f10:plan in an agent." },
  { value: "reviews", label: "Reviews", asks: "findings", empty: "No review is saved yet", fill: "Use /f10:review in an agent." },
  { value: "explains", label: "Explains", asks: "explain", empty: "No explain is saved yet", fill: "Open a task's page and press Explain this, or use /f10:explain in an agent." },
  { value: "audits", label: "Audits", asks: "audit", empty: "No audit is saved yet", fill: "Run one here, or with /f10:audit in an agent." },
  { value: "other", label: "Other", asks: "other", empty: "Nothing else is saved yet", fill: "Verdicts, debug briefs, spikes and handoffs show up here." },
];

const STEP = 50;
/** How many notes one call answers. */
const NOTES = 100;
/** How long typing rests before the list is asked for. */
const REST_MS = 200;

/** useNotes is the notes of files, each asked for once for each time its file was written. An explain's depends on the branches, so it is asked with every list. */
function useNotes(project: string, files: BrowsedArtifact[] | undefined): (f: BrowsedArtifact) => ArtifactNote | undefined {
  const [, redraw] = useState(0);
  const kept = useRef(new Map<string, { at: number; note?: ArtifactNote }>());
  const at = (f: BrowsedArtifact) => (f.written ? timestampMs(f.written) : 0);

  useEffect(() => {
    let gone = false;
    const want = (files ?? []).filter((f) => f.key?.kindName === "explain" || kept.current.get(idOf(f.key))?.at !== at(f));
    (async () => {
      for (let i = 0; i < want.length && !gone; i += NOTES) {
        const some = want.slice(i, i + NOTES);
        const { notes } = await api.artifacts.getArtifactNotes({ project, artifacts: some.flatMap((f) => f.key ?? []) });
        if (gone) return;
        const got = new Map(notes.map((n) => [idOf(n.key), n]));
        for (const f of some) kept.current.set(idOf(f.key), { at: at(f), note: got.get(idOf(f.key)) });
        redraw((n) => n + 1);
      }
      // the rows say what matters without their notes
    })().catch(() => {});
    return () => {
      gone = true;
    };
  }, [files]);
  return (f) => kept.current.get(idOf(f.key))?.note;
}

/** ArtifactsView is every file kept for the project, newest first. Another project starts it afresh. */
export function ArtifactsView(props: { project: string; filter?: Filter; query: string }) {
  return <Listing key={props.project} {...props} />;
}

function Listing({ project, filter, query }: { project: string; filter?: Filter; query: string }) {
  const at = FILTERS.find((f) => f.value === (filter ?? ""))!;
  const [text, setText] = useState(query);
  const [limit, setLimit] = useState(STEP);
  const [got, setGot] = useState<{ files: BrowsedArtifact[]; total: number; for: string; at: string } | null>(null);
  const [error, setError] = useState("");
  const [reads, setReads] = useState(0);
  const search = useRef<HTMLInputElement>(null);
  useFind(() => search.current);

  // each read is numbered, so an answer to an older search never lands over a newer one
  const asked = useRef(0);
  const words = text.trim();
  const read = async () => {
    const mine = ++asked.current;
    try {
      const res = await api.artifacts.browseArtifacts({ project, filter: at.asks, query: words, limit });
      if (mine !== asked.current) return;
      rememberTitles(project, res.artifacts.flatMap((a) => (a.task?.title ? [a.task] : [])));
      setGot({ files: res.artifacts, total: res.total, for: words, at: at.value });
      setReads((n) => n + 1);
      setError("");
    } catch (e) {
      if (mine === asked.current) setError(message(e));
    }
  };
  const typed = useRef(words);
  useEffect(() => {
    // only typing waits: a filter, and more of the list, are asked for at once
    const t = setTimeout(() => void read(), typed.current === words ? 0 : REST_MS);
    typed.current = words;
    return () => clearTimeout(t);
  }, [words, limit, at]);
  useEffect(() => () => void ++asked.current, []);

  // a file is written by an agent, which tells the page nothing
  const again = useRef(read);
  again.current = read;
  useEffect(() => {
    const seen = () => document.visibilityState === "visible" && void again.current();
    document.addEventListener("visibilitychange", seen);
    return () => document.removeEventListener("visibilitychange", seen);
  }, []);

  // the sidebar, or Back, may change the address under the list
  useEffect(() => {
    if (query !== words) setText(query);
  }, [query]);

  const hrefOf = (to: string, q: string) => hrefTo(project, { page: "artifacts", ...(to && { filter: to as Filter }) }, { q }) ?? "/";
  const look = (q: string) => {
    setText(q);
    setLimit(STEP);
    // in the address, so Back from a file finds the same list
    rename(hrefOf(at.value, q.trim()));
  };
  const explains = !filter || filter === "explains";
  const { runs } = useExplainRuns(explains ? project : "");
  const done = doneCount(runs);
  useEffect(() => {
    if (done) void again.current();
  }, [done]);

  const shown = got?.at === at.value ? got : null;
  const noteOf = useNotes(project, shown?.files);
  const more = shown ? shown.total - shown.files.length : 0;

  return (
    <PageFrame
      title="Artifacts"
      lead="Everything written down in this project. Each file is on its task's page too."
      end={canOpen("audit") && <Button onClick={() => openPanel("audit")}>Run an audit</Button>}
    >
      <div class="f-artifacts-find">
        <SearchField label="Search by title, task or kind" value={text} onInput={look} inputRef={search} />
        <Segmented
          label="Which files"
          options={FILTERS}
          value={at.value}
          onChange={(to) => {
            if (to === at.value) return;
            setLimit(STEP);
            navigate(hrefOf(to, words));
          }}
        />
      </div>
      {!filter && !words && <DemoCards project={project} read={reads} />}
      {explains && <RunRows runs={shownRuns(runs)} project={project} />}
      {(!filter || filter === "audits") && <AuditRuns project={project} onReport={() => void again.current()} />}
      {error && (
        <Notice tone="bad" action={<Button onClick={() => void read()}>Try again</Button>}>
          The files were not read: {error}
        </Notice>
      )}
      {!shown && !error && <Skeleton of="rows" />}
      {shown && shown.files.length === 0 && (shown.for ? <EmptyState title={`Nothing matches "${shown.for}"`} /> : <EmptyState title={at.empty}>{at.fill}</EmptyState>)}
      {shown && shown.files.length > 0 && <ArtifactList files={shown.files} noteOf={noteOf} whole={more === 0} project={project} />}
      {more > 0 && (
        <div>
          <Button onClick={() => setLimit(limit + STEP)}>Show {Math.min(more, STEP)} more</Button>
        </div>
      )}
    </PageFrame>
  );
}
