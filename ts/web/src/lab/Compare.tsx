import type { FileTreeRowDecoration } from "@pierre/trees";
import { useEffect, useMemo, useState } from "preact/hooks";

import { href, navigate, onLink, route } from "../router";
import { compare as loadCompare, CompareError, type ComparedFile, type Comparison, type LabFile, type RunInfo, type Status } from "./api";
import { isPaletteKey, Palette } from "./Palette";
import { Tree } from "./Tree";
import { Viewer, type Sides, type ViewMode } from "./Viewer";

/** What the compare view shows for a file: each run's own diff, or A's result against B's. */
export type CompareMode = "each" | "after";

/** compareHref is the address of a comparison, with its file and view kept. */
export function compareHref(a: string, b: string, file?: string, cmp: CompareMode = "each", mode: ViewMode = "split"): string {
  return href("/", {
    run: a,
    vs: b,
    file,
    cmp: cmp === "after" ? "after" : undefined,
    view: cmp === "after" && mode === "unified" ? "unified" : undefined,
  });
}

const touched = (s: Status) => s !== "unchanged";

const statusColor: Record<Status, string> = {
  added: "var(--ok)",
  modified: "var(--warn)",
  deleted: "var(--bad)",
  unchanged: "var(--muted)",
};

/**
 * touchMark is the tree's mark for a compared file: A and B for the runs
 * that touched it, each in its status's color, and = when both left it the
 * same. A file neither touched carries none.
 */
export function touchMark(f: ComparedFile): Extract<FileTreeRowDecoration, { text: string }> | null {
  const parts = [];
  if (touched(f.a)) parts.push({ text: "A", color: statusColor[f.a] });
  if (touched(f.b)) parts.push({ text: "B", color: statusColor[f.b] });
  if (parts.length === 0) return null;
  if (parts.length === 2 && f.same) parts.push({ text: "=", color: "var(--muted)" });
  const says = (run: string, s: Status) => `${run} ${s === "unchanged" ? "left it alone" : s}`;
  const title = `${says("A", f.a)}, ${says("B", f.b)}${parts.length === 3 ? ", same result" : ""}`;
  return { text: parts.map((p) => p.text).join(""), title, parts };
}

/** treeFiles is the comparison as the tree lists it: a status only where both runs agree on one. */
export function treeFiles(files: ComparedFile[]): LabFile[] {
  return files.map((f) => ({ path: f.path, status: f.a === f.b ? f.a : "unchanged", link: f.link }));
}

/**
 * againstSides diffs A's after tree against B's. A run whose after tree
 * lacks the file gives that side nothing, so the file reads as added or deleted.
 */
export function againstSides(a: string, b: string, f: ComparedFile): { sides: Sides; status: Status } {
  const hasA = f.a !== "deleted" && !(f.a === "unchanged" && f.b === "added");
  const hasB = f.b !== "deleted" && !(f.b === "unchanged" && f.a === "added");
  const status: Status = hasA && hasB ? "modified" : hasA ? "deleted" : "added";
  return {
    sides: { before: hasA ? { run: a, side: "after" } : null, after: hasB ? { run: b, side: "after" } : null },
    status,
  };
}

/** label names a run by its title and, when its summary has one, its agent. */
function label(r: RunInfo): string {
  const agent = r.summary?.agent;
  return (r.title || r.id) + (typeof agent === "string" && agent ? ` (${agent})` : "");
}

/**
 * Compare is two runs of one before tree: their files merged and marked by
 * which run touched each, and for the open file either each run's diff side
 * by side, or one diff of A's result against B's.
 */
export function Compare({ a, b }: { a: string; b: string }) {
  const q = route.value.q;
  const path = q.get("file") ?? undefined;
  const cmp: CompareMode = q.get("cmp") === "after" ? "after" : "each";
  const mode: ViewMode = q.get("view") === "unified" ? "unified" : "split";

  const [c, setC] = useState<Comparison>();
  const [error, setError] = useState<string>();
  const [palette, setPalette] = useState(false);

  useEffect(() => {
    setC(undefined);
    setError(undefined);
    loadCompare(a, b).then(setC, (e: Error) =>
      // a refusal's text already says the pair cannot be compared and why
      setError(e instanceof CompareError && e.refused ? e.message : `could not load ${a} against ${b}: ${e.message}`),
    );
  }, [a, b]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!isPaletteKey(e)) return;
      e.preventDefault();
      setPalette(true);
    };
    addEventListener("keydown", onKey);
    return () => removeEventListener("keydown", onKey);
  }, []);

  const byPath = useMemo(() => new Map(c?.files.map((f) => [f.path, f])), [c]);
  const files = useMemo(() => (c ? treeFiles(c.files) : []), [c]);
  const open = (p: string) => navigate(compareHref(a, b, p, cmp, mode));

  if (error) {
    return (
      <div class="run" onClick={onLink}>
        <p class="note bad">
          {error}. <a href="/">back to the runs</a>
        </p>
      </div>
    );
  }
  if (!c) return <p class="note">loading {a} and {b}…</p>;

  const f = path ? byPath.get(path) : undefined;
  const byA = c.files.filter((x) => touched(x.a)).length;
  const byB = c.files.filter((x) => touched(x.b)).length;
  const agree = c.files.filter((x) => touched(x.a) && touched(x.b) && x.same).length;

  return (
    <div class="run compare" onClick={onLink}>
      <header class="bar">
        <a href="/">runs</a>
        <h1>
          <span class="who">A</span> {label(c.a)} <span class="vs">against</span> <span class="who">B</span> {label(c.b)}
        </h1>
        <span class="counts">
          A touched {byA} · B touched {byB} · {agree} the same
        </span>
        <span class="grow" />
        <button type="button" onClick={() => setPalette(true)} title="Go to file (⌘P)">
          go to file
        </button>
        <span class="toggle">
          <a href={compareHref(a, b, path, "each", mode)} class={cmp === "each" ? "on" : ""}>
            each run's changes
          </a>
          <a href={compareHref(a, b, path, "after", mode)} class={cmp === "after" ? "on" : ""}>
            A against B
          </a>
        </span>
        {cmp === "after" && (
          <span class="toggle">
            {(["split", "unified"] as const).map((m) => (
              <a key={m} href={compareHref(a, b, path, cmp, m)} class={m === mode ? "on" : ""}>
                {m}
              </a>
            ))}
          </span>
        )}
      </header>
      <div class="panes">
        <nav class="side">
          <Tree
            files={files}
            selected={path}
            onOpen={(p) => p !== path && open(p)}
            decorate={(p) => {
              const x = byPath.get(p);
              return x ? touchMark(x) : null;
            }}
          />
        </nav>
        <section class="main">
          {!f ? (
            <p class="note">{path ? `${path} is in neither run` : "Pick a file, or press ⌘P."}</p>
          ) : cmp === "after" ? (
            <Against a={a} b={b} f={f} mode={mode} />
          ) : (
            <div class="columns">
              <Column run={a} who="A" status={f.a} other={f.b} path={f.path} />
              <Column run={b} who="B" status={f.b} other={f.a} path={f.path} />
            </div>
          )}
        </section>
      </div>
      {palette && (
        <Palette
          paths={files.map((x) => x.path)}
          onOpen={(p) => {
            setPalette(false);
            open(p);
          }}
          onClose={() => setPalette(false)}
        />
      )}
    </div>
  );
}

/** inTrees is false for a path only the other run added, which neither of this run's trees holds. */
export function inTrees(status: Status, other: Status): boolean {
  return touched(status) || other !== "added";
}

interface ColumnProps {
  run: string;
  who: string;
  status: Status;
  /** The other run's status, which says whether an untouched path exists here at all. */
  other: Status;
  path: string;
}

/** Column is one run's own view of a file; one the run left alone shows whole from the shared before tree. */
function Column({ run, who, status, other, path }: ColumnProps) {
  const there = inTrees(status, other);
  return (
    <div class="column">
      <h2>
        <span class="who">{who}</span> {touched(status) ? status : there ? `not changed by ${who}` : `not in ${who}'s tree`}
      </h2>
      {there && <Viewer key={`${run}\0${path}`} run={run} file={{ path, status }} mode="unified" />}
    </div>
  );
}

/** Against is one diff of A's result against B's, or a line saying they agree. */
function Against({ a, b, f, mode }: { a: string; b: string; f: ComparedFile; mode: ViewMode }) {
  if (f.same) return <p class="note">Both runs left {f.path} the same.</p>;
  const { sides, status } = againstSides(a, b, f);
  return <Viewer key={f.path} run={a} file={{ path: f.path, status }} sides={sides} mode={mode} />;
}
