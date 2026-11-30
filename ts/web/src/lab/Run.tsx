import { useEffect, useMemo, useState } from "preact/hooks";

import { href, navigate, onLink, route } from "../router";
import { files as loadFiles, type LabFile } from "./api";
import { isPaletteKey, Palette } from "./Palette";
import { Search } from "./Search";
import { Tree } from "./Tree";
import { Viewer, type ViewMode } from "./Viewer";

/** fileHref is the address of a file of a run, with the view kept. */
export function fileHref(run: string, file: string, mode: ViewMode, line?: number): string {
  return href("/", { run, file, view: mode === "split" ? undefined : mode, line: line ? String(line) : undefined });
}

/** Run is one run: its tree, the open file, and the palette and search over them. */
export function Run({ run, back }: { run: string; back: boolean }) {
  const q = route.value.q;
  const path = q.get("file") ?? undefined;
  const mode: ViewMode = q.get("view") === "unified" ? "unified" : "split";
  const line = Number(q.get("line")) || undefined;

  const [files, setFiles] = useState<LabFile[]>();
  const [error, setError] = useState<string>();
  const [palette, setPalette] = useState(false);
  const [searching, setSearching] = useState(false);

  useEffect(() => {
    loadFiles(run).then(setFiles, (e: Error) => setError(e.message));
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
  const open = (p: string, at?: number) => navigate(fileHref(run, p, mode, at));

  if (error) return <p class="note bad">{error}</p>;
  if (!files) return <p class="note">loading {run}…</p>;

  return (
    <div class="run" onClick={onLink}>
      <header class="bar">
        {back && <a href="/">runs</a>}
        <h1>{run}</h1>
        <span class="counts">{counts(files)}</span>
        <span class="grow" />
        <button type="button" onClick={() => setSearching((v) => !v)} title="Search the files (⇧⌘F)">
          search
        </button>
        <button type="button" onClick={() => setPalette(true)} title="Go to file (⌘P)">
          go to file
        </button>
        {file?.status === "modified" && (
          <span class="toggle">
            {(["split", "unified"] as const).map((m) => (
              <a key={m} href={fileHref(run, file.path, m, line)} class={m === mode ? "on" : ""}>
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
            <Viewer key={file.path} run={run} file={file} mode={mode} line={line} />
          ) : (
            <p class="note">{path ? `${path} is not in this run` : "Pick a file, or press ⌘P."}</p>
          )}
        </section>
        {searching && <Search run={run} onOpen={open} onClose={() => setSearching(false)} />}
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

function counts(files: LabFile[]): string {
  const n = (s: LabFile["status"]) => files.filter((f) => f.status === s).length;
  return `${n("added")} added · ${n("modified")} modified · ${n("deleted")} deleted`;
}
