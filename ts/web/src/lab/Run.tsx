import { useEffect, useMemo, useState } from "preact/hooks";

import { href, navigate, onLink, route } from "../router";
import {
  files as loadFiles,
  timeline as loadTimeline,
  type LabFile,
  type LineRange,
  type RunInfo,
  type Step,
  type Timeline as Steps,
} from "./api";
import { isPaletteKey, Palette } from "./Palette";
import { Search } from "./Search";
import { formatLines, opens, parseLines } from "./steps";
import { Timeline } from "./Timeline";
import { Tree } from "./Tree";
import { Viewer, type ViewMode } from "./Viewer";

/**
 * fileHref is the address of a file of a run, with the view kept. line is
 * one line or a range to select, and step the timeline step to show.
 */
export function fileHref(run: string, file: string, mode: ViewMode, line?: number | LineRange, step?: number): string {
  const lines = typeof line === "number" ? { start: line, end: line } : line;
  return href("/", {
    run,
    file,
    view: mode === "split" ? undefined : mode,
    line: lines ? formatLines(lines) : undefined,
    step: step === undefined ? undefined : String(step),
  });
}

/**
 * stepHref is where picking a step goes. A call that wrote lines still in
 * the after tree opens the first of them. One that names a file opens it,
 * and any other keeps the open file.
 */
export function stepHref(run: string, s: Step, mode: ViewMode, file?: string, line?: LineRange): string {
  const first = s.lines?.[0];
  if (first) return fileHref(run, first.path, mode, { start: first.start, end: first.end }, s.n);
  if (opens(s)) return fileHref(run, s.path, mode, undefined, s.n);
  return fileHref(run, file ?? "", mode, line, s.n);
}

/** Run is one run: its tree, the open file, and the palette and search over them. */
export function Run({ run, info, back }: { run: string; info?: RunInfo; back: boolean }) {
  const q = route.value.q;
  const path = q.get("file") ?? undefined;
  const mode: ViewMode = q.get("view") === "unified" ? "unified" : "split";
  const line = parseLines(q.get("line"));
  const stepParam = q.get("step");
  const step = stepParam === null ? undefined : Number(stepParam);

  const [files, setFiles] = useState<LabFile[]>();
  const [error, setError] = useState<string>();
  const [palette, setPalette] = useState(false);
  const [searching, setSearching] = useState(false);
  const [steps, setSteps] = useState<Steps>();
  const [stepsError, setStepsError] = useState<string>();
  const [showSteps, setShowSteps] = useState(true);

  useEffect(() => {
    loadFiles(run).then(setFiles, (e: Error) => setError(e.message));
    // the file view works without a timeline, so its failure stays in its panel
    loadTimeline(run).then(setSteps, (e: Error) => setStepsError(e.message));
  }, [run]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (isPaletteKey(e)) {
        // the browser's print dialog would open otherwise
        e.preventDefault();
        setPalette(true);
      } else if (e.key.toLowerCase() === "f" && (e.metaKey || e.ctrlKey) && e.shiftKey) {
        e.preventDefault();
        setSearching(true);
      }
    };
    addEventListener("keydown", onKey);
    return () => removeEventListener("keydown", onKey);
  }, []);

  const paths = useMemo(() => files?.map((f) => f.path) ?? [], [files]);
  const file = files?.find((f) => f.path === path);
  const open = (p: string, at?: number) => navigate(fileHref(run, p, mode, at, step));

  if (error) return <p class="note bad">{error}</p>;
  if (!files) return <p class="note">loading {run}…</p>;

  return (
    <div class="run" onClick={onLink}>
      <header class="bar">
        {back && <a href="/">runs</a>}
        <h1>{info?.title || run}</h1>
        <span class="counts">{counts(files)}</span>
        <About info={info} />
        <span class="grow" />
        <button type="button" onClick={() => setSearching((v) => !v)} title="Search the files (⇧⌘F)">
          search
        </button>
        <button type="button" onClick={() => setPalette(true)} title="Go to file (⌘P)">
          go to file
        </button>
        <button type="button" onClick={() => setShowSteps((v) => !v)} aria-pressed={showSteps} title="The agent's steps">
          timeline
        </button>
        {file?.status === "modified" && (
          <span class="toggle">
            {(["split", "unified"] as const).map((m) => (
              <a key={m} href={fileHref(run, file.path, m, line, step)} class={m === mode ? "on" : ""}>
                {m}
              </a>
            ))}
          </span>
        )}
      </header>
      <div class="panes">
        <nav class="side">
          <Tree files={files} selected={path} onOpen={(p) => p !== path && open(p)} />
        </nav>
        <section class="main">
          {file ? (
            <Viewer
              key={file.path}
              run={run}
              file={file}
              mode={mode}
              line={line}
              writers={steps?.files[file.path]}
              steps={steps?.steps}
              onMark={(n) => {
                setShowSteps(true);
                navigate(fileHref(run, file.path, mode, line, n));
              }}
            />
          ) : (
            <p class="note">{path ? `${path} is not in this run` : "Pick a file, or press ⌘P."}</p>
          )}
        </section>
        {searching && <Search run={run} onOpen={open} onClose={() => setSearching(false)} />}
        {showSteps &&
          (steps ? (
            <Timeline
              steps={steps.steps}
              selected={step}
              onPick={(s) => navigate(stepHref(run, s, mode, path, line))}
            />
          ) : (
            <aside class="timeline">
              <p class={stepsError ? "note bad" : "note"}>{stepsError ?? "loading the timeline…"}</p>
            </aside>
          ))}
      </div>
      {palette && (
        <Palette
          paths={paths}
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

/** About is what the source says of the run beside its files: the change's branch, base and PR, and its note. */
function About({ info }: { info?: RunInfo }) {
  const s = info?.summary ?? {};
  const text = (k: string) => (typeof s[k] === "string" ? (s[k] as string) : undefined);
  const branch = text("branch");
  const base = text("base");
  const pr = text("pr");
  return (
    <>
      {branch && base && (
        <span class="counts">
          {base} ← {branch}
        </span>
      )}
      {pr && (
        <a href={pr} target="_blank" rel="noreferrer">
          PR
        </a>
      )}
      {info?.note && <span class="note">{info.note}</span>}
    </>
  );
}

function counts(files: LabFile[]): string {
  const n = (s: LabFile["status"]) => files.filter((f) => f.status === s).length;
  return `${n("added")} added · ${n("modified")} modified · ${n("deleted")} deleted`;
}
