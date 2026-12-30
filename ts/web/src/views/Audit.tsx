import type { ComponentChildren } from "preact";
import { useMemo } from "preact/hooks";

import { type AuditBlock, type AuditFinding, type AuditSection, RecordKind } from "../../../gen/f10/v1/records_pb";
import { ago } from "../format";
import { Fold } from "../kit/Fold";
import "../kit/tone.css";
import { RecordPage, untitled } from "../records/RecordPage";
import { useRecord } from "../records/useRecord";
import { countWords, movedWords, rangeWords } from "../records/words";
import { Document } from "../task/Document";
import { TaskLink } from "../task/links";
import { OpenRow } from "../task/OpenRow";
import { cap } from "../task/progress";
import "../task/rows.css";

/** AuditView is one audit report. Another starts the page afresh, with nothing open. */
export function AuditView(props: { project: string; name: string }) {
  return <AuditPage key={`${props.project}\n${props.name}`} {...props} />;
}

function AuditPage({ project, name }: { project: string; name: string }) {
  const read = useRecord(project, RecordKind.AUDIT, name);
  const r = read.got?.record;
  const title = r?.subject || name;
  return (
    <RecordPage
      read={read}
      back={{ path: "/audits", label: "Audits" }}
      project={project}
      title={title}
      facts={[
        ["Findings", r && countWords(r)],
        ["Written", ago(r?.written)],
        ["Range", r && rangeWords(r)],
        ["Reviewers", r?.reviewers],
        ["Branch", r?.branch],
        ["The code", r && movedWords(r.moved)],
      ]}
    >
      {read.got && <Report sections={read.got.sections} text={untitled(read.got.text, title)} project={project} />}
    </RecordPage>
  );
}

const is = (...titles: string[]) => (s: AuditSection) => titles.includes(s.title.toLowerCase());
const verdicts = is("verdict");
const found = is("bugs", "phases");

/** Report is the verdict, the findings, then every other part in the report's order. */
function Report({ sections, text, project }: { sections: AuditSection[]; text: string; project: string }) {
  // the bugs a cluster lists again, by their place among the findings that are no repeat
  const again = useMemo(() => {
    const out = new Map<number, AuditBlock[]>();
    for (const b of sections.flatMap((s) => s.blocks)) {
      const n = b.finding?.sameAs;
      if (n) out.set(n, [...(out.get(n) ?? []), b]);
    }
    return out;
  }, [sections]);
  const own = useMemo(() => sections.flatMap((s) => s.blocks).filter((b) => b.finding && !b.finding.sameAs), [sections]);

  // a report with no part it knows is read as it was written
  if (!sections.some((s) => verdicts(s) || found(s))) return <Document text={text} />;

  const rest = sections.filter((s) => !verdicts(s) && !found(s));
  const empty = rest.filter((s) => s.blocks.length === 0);
  const part = (s: AuditSection) => (
    <section key={s.title} data-part={s.title.toLowerCase()}>
      <h2>{s.title}</h2>
      {s.blocks.length > 0 ? <Blocks blocks={s.blocks} own={own} again={again} project={project} /> : <p>None.</p>}
    </section>
  );
  return (
    <>
      {sections.filter(verdicts).map(part)}
      {sections.filter(found).map(part)}
      <div>
        {rest
          .filter((s) => s.blocks.length > 0)
          .map((s, i) => (
            <Fold key={i} summary={s.title || "How it opens"}>
              {/* its header is lines of facts, which markdown would run together */}
              <Document text={textOf(s)} plain={!s.title} />
            </Fold>
          ))}
        {empty.length > 0 && <p class="f-small f-muted">Nothing under {empty.map((s) => s.title).join(", ")}.</p>}
      </div>
    </>
  );
}

const textOf = (s: AuditSection) => s.blocks.map((b) => b.text).join("").trim();

type Known = { own: AuditBlock[]; again: Map<number, AuditBlock[]>; project: string };

/** Blocks draws a section where each piece stands: findings side by side as one list, and any other text as it is. */
function Blocks({ blocks, ...known }: Known & { blocks: AuditBlock[] }) {
  const out: ComponentChildren[] = [];
  let row: AuditBlock[] = [];
  const end = () => {
    if (row.length > 0)
      out.push(
        <ul key={out.length} class="f-rows">
          {row.map((b, i) => (
            <Finding key={i} block={b} {...known} />
          ))}
        </ul>,
      );
    row = [];
  };
  for (const b of blocks) {
    if (b.finding) row.push(b);
    else if (b.text.trim()) {
      end();
      out.push(<Document key={out.length} text={b.text} />);
    }
  }
  end();
  return <>{out}</>;
}

const TONES: Record<string, string> = { fixed: "f-ok", verified: "f-warn" };

/** titleOf is a finding's title as words, since a row draws no markdown. One that opens with code keeps its case. */
const titleOf = (f?: AuditFinding) => {
  const title = f?.title ?? "";
  return (title.startsWith("`") ? title : cap(title)).replace(/`/g, "");
};

const nameOf = (f: AuditFinding) => f.number || f.ids.join(", ");

function Finding({ block, own, again, project }: Known & { block: AuditBlock }) {
  const f = block.finding!;
  if (f.sameAs) {
    const bug = own[f.sameAs - 1]?.finding;
    return (
      <li>
        <span class="word f-muted">Above</span>
        <div class="grow">{[bug && nameOf(bug), titleOf(bug) || titleOf(f)].filter(Boolean).join(": ")}</div>
      </li>
    );
  }
  const twins = again.get(own.indexOf(block) + 1) ?? [];
  const severity = f.severity || twins.map((t) => t.finding?.severity).find(Boolean) || "";
  const where = f.where || twins.map((t) => t.finding?.where).find(Boolean) || "";
  return (
    <OpenRow
      word={cap(f.state || severity || "finding")}
      tone={TONES[f.state] ?? "f-muted"}
      title={titleOf(f)}
      brief={[nameOf(f), f.state && severity && `${severity} severity`].filter(Boolean).join(", ")}
      where={where}
      // outside the row's own summary, where a link would open and close it
      links={f.tasks.map((t) => (
        <TaskLink key={t} task={{ id: t }} project={project} inline />
      ))}
    >
      {[block, ...twins].map((b, i) => (
        <Document key={i} text={b.text} />
      ))}
    </OpenRow>
  );
}
