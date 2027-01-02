import { useEffect, useRef, useState } from "preact/hooks";

import { type Record, RecordKind } from "../../../gen/f10/v1/records_pb";
import { message } from "../api";
import { Button } from "../kit/Button";
import { EmptyState } from "../kit/EmptyState";
import { Notice } from "../kit/Notice";
import { SearchField } from "../kit/SearchField";
import { Segmented } from "../kit/Segmented";
import { Skeleton } from "../kit/Skeleton";
import "../kit/tone.css";
import { AuditRuns } from "../records/AuditRuns";
import { RunRows } from "../records/RunRows";
import { doneCount, shownRuns, useExplainRuns } from "../records/runs";
import "../records/records.css";
import { changedWords, countWords, datesOf, titleOf } from "../records/words";
import type { List } from "../places";
import { navigate, rename } from "../router";
import { useFind } from "../shell/keys";
import { PageFrame } from "../shell/PageFrame";
import { canOpen, openPanel } from "../shell/panels";
import { api, hrefTo } from "../store";
import { LinkedText } from "../task/Document";
import { TaskLink } from "../task/links";
import "../task/rows.css";

type Kind = RecordKind.EXPLAIN | RecordKind.AUDIT;

const LISTS = [
  { value: "explains", label: "Explains" },
  { value: "audits", label: "Audits" },
];

const PAGE = {
  [RecordKind.EXPLAIN]: {
    page: "explains",
    one: "explain",
    lead: "What was explained, to read again.",
    search: "Search by subject",
    empty: "No explain is saved yet",
    fill: "Open a task's page and press Explain this, or use /f10:explain in an agent.",
    failed: "The explains were not read",
  },
  [RecordKind.AUDIT]: {
    page: "audits",
    one: "audit",
    lead: "How the work of a window fits together, and what was found.",
    search: "Search by window",
    empty: "No audit is saved yet",
    fill: "Run one here, or with /f10:audit in an agent.",
    failed: "The audits were not read",
  },
} as const;

const STEP = 50;
/** How long typing rests before the list is asked for. */
const REST_MS = 200;

/** RecordsView is the list of one kind of record. The other kind is a list of its own, so it starts afresh. */
export function RecordsView(props: { project: string; kind: Kind; query: string }) {
  return <RecordList key={`${props.project}\n${props.kind}`} {...props} />;
}

function RecordList({ project, kind, query }: { project: string; kind: Kind; query: string }) {
  const page = PAGE[kind];
  const [text, setText] = useState(query);
  const [limit, setLimit] = useState(STEP);
  const [got, setGot] = useState<{ records: Record[]; total: number; for: string } | null>(null);
  const [error, setError] = useState("");
  const search = useRef<HTMLInputElement>(null);
  useFind(() => search.current);

  // each read is numbered, so an answer to an older search never lands over a newer one
  const reads = useRef(0);
  const subject = text.trim();
  const read = async () => {
    const mine = ++reads.current;
    try {
      const res = await api.records.listRecords({ project, kind, subject, limit, latest: true });
      if (mine !== reads.current) return;
      setGot({ records: res.records, total: res.total, for: subject });
      setError("");
    } catch (e) {
      if (mine === reads.current) setError(message(e));
    }
  };
  const first = useRef(true);
  useEffect(() => {
    const t = setTimeout(() => void read(), first.current ? 0 : REST_MS);
    first.current = false;
    return () => clearTimeout(t);
  }, [subject, limit]);
  useEffect(() => () => void ++reads.current, []);

  // a record is written by an agent, which tells the page nothing
  const again = useRef(read);
  again.current = read;
  useEffect(() => {
    const seen = () => document.visibilityState === "visible" && void again.current();
    document.addEventListener("visibilitychange", seen);
    return () => document.removeEventListener("visibilitychange", seen);
  }, []);

  // the tab, or Back, may change the address under the list
  useEffect(() => {
    if (query !== subject) setText(query);
  }, [query]);

  const look = (q: string) => {
    setText(q);
    // in the address, so Back from a record finds the same list
    rename(hrefTo(project, { page: page.page }, { q: q.trim() }) ?? "/");
  };
  const explains = kind === RecordKind.EXPLAIN;
  const { runs } = useExplainRuns(explains ? project : "");
  const done = doneCount(runs);
  useEffect(() => {
    if (done) void again.current();
  }, [done]);
  const dates = datesOf(got?.records ?? []);
  const more = got ? got.total - got.records.length : 0;

  return (
    <PageFrame
      title="Artifacts"
      lead={page.lead}
      end={
        <>
          {kind === RecordKind.AUDIT && canOpen("audit") && <Button onClick={() => openPanel("audit")}>Run an audit</Button>}
          <Segmented label="Which records" options={LISTS} value={page.page} onChange={(to) => to !== page.page && navigate(hrefTo(project, { page: to as List }) ?? "/")} />
        </>
      }
    >
      {explains && <RunRows runs={shownRuns(runs)} project={project} />}
      {kind === RecordKind.AUDIT && <AuditRuns project={project} onReport={() => void again.current()} />}
      <SearchField label={page.search} value={text} onInput={look} inputRef={search} />
      {error && (
        <Notice tone="bad" action={<Button onClick={() => void read()}>Try again</Button>}>
          {page.failed}: {error}
        </Notice>
      )}
      {!got && !error && <Skeleton of="rows" />}
      {got && got.records.length === 0 && (got.for ? <EmptyState title={`Nothing matches "${got.for}"`} /> : <EmptyState title={page.empty}>{page.fill}</EmptyState>)}
      {got && got.records.length > 0 && (
        <ul class="f-rows">
          {got.records.map((r) => (
            <li key={r.name} data-record={r.name}>
              <div class="grow">
                <a href={hrefTo(project, { page: page.one, name: r.name })}>
                  <b>{titleOf(r)}</b>
                </a>
                {kind === RecordKind.AUDIT && <p class="f-muted">{countWords(r)}</p>}
                {r.asked && (
                  <p class="f-muted">
                    Asked: <LinkedText text={r.asked} />
                  </p>
                )}
                {(r.task || changedWords(r)) && (
                  <p class="f-muted">
                    {r.task && <TaskLink task={{ id: r.task }} project={project} inline idOnly />}
                    {r.task && changedWords(r) && ". "}
                    {changedWords(r)}
                  </p>
                )}
              </div>
              <span class="f-small f-muted">{dates.get(r.name)}</span>
            </li>
          ))}
        </ul>
      )}
      {more > 0 && (
        <div>
          <Button onClick={() => setLimit(limit + STEP)}>Show {Math.min(more, STEP)} more</Button>
        </div>
      )}
    </PageFrame>
  );
}
