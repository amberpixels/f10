import { CodeView, getFiletypeFromFileName, parseDiffFromFile, type CodeViewItem } from "@pierre/diffs";
import { useEffect, useRef, useState } from "preact/hooks";

import { content, type FileWriters, type LabFile, type LineRange, type Step } from "./api";
import { bundledLanguages } from "./langs";
import { markLabel, marks, type Writers } from "./steps";
import { viewerThemes } from "./themes";

export type ViewMode = "split" | "unified";

/** What the viewer shows for a file, decided by its status and bytes. */
export type Shown =
  | { kind: "diff"; before: string; after: string }
  | { kind: "file"; text: string }
  | { kind: "binary"; size: number }
  | { kind: "missing" };

/** isBinary reads a NUL in the first 8 KB as a binary file, as git does. */
export function isBinary(b: Uint8Array): boolean {
  return b.subarray(0, 8192).includes(0);
}

/**
 * shown picks the view: a modified file diffs before against after, a
 * deleted one shows whole from before, any other whole from after.
 */
export function shown(status: LabFile["status"], before: Uint8Array | null, after: Uint8Array | null): Shown {
  const dec = new TextDecoder();
  if (status === "modified" && before && after) {
    if (isBinary(before) || isBinary(after)) return { kind: "binary", size: after.length };
    return { kind: "diff", before: dec.decode(before), after: dec.decode(after) };
  }
  const one = status === "deleted" ? before : after;
  if (!one) return { kind: "missing" };
  if (isBinary(one)) return { kind: "binary", size: one.length };
  return { kind: "file", text: dec.decode(one) };
}

/** lang is the grammar for a path, or plain text when the lab carries none for it. */
export function lang(path: string): string {
  const ft = getFiletypeFromFileName(path.split("/").pop()!);
  return Object.hasOwn(bundledLanguages, ft) ? ft : "text";
}

/**
 * item is the view of a file, with a mark on each span the timeline names.
 * Spans number the after tree, so a diff marks its additions side and a
 * whole file only when it is the after tree's: an added file.
 */
export function item(path: string, s: Shown, status: LabFile["status"], writers?: FileWriters): CodeViewItem<Writers> | null {
  const file = { name: path.split("/").pop()!, lang: lang(path) };
  const spans = writers?.spans ?? [];
  if (s.kind === "diff") {
    return {
      id: path,
      type: "diff",
      fileDiff: parseDiffFromFile({ ...file, contents: s.before }, { ...file, contents: s.after }),
      annotations: marks(spans).map((m) => ({ ...m, side: "additions" as const })),
    };
  }
  if (s.kind === "file") {
    return { id: path, type: "file", file: { ...file, contents: s.text }, annotations: status === "added" ? marks(spans) : [] };
  }
  return null;
}

/** A Ref is one tree of one run, which a view reads a side from. */
export interface Ref {
  run: string;
  side: "before" | "after";
}

/** Sides is where a view reads its two texts, null for a side it has none of. */
export interface Sides {
  before: Ref | null;
  after: Ref | null;
}

/** runSides is one run's own two trees, skipping the side its status says is empty. */
export function runSides(run: string, status: LabFile["status"]): Sides {
  return {
    before: status === "added" ? null : { run, side: "before" },
    after: status === "deleted" ? null : { run, side: "after" },
  };
}

interface Props {
  /** The run the view reads both sides of, unless sides names others. */
  run: string;
  file: LabFile;
  sides?: Sides;
  mode: ViewMode;
  /** Lines of the after side to scroll to and select. */
  line?: LineRange;
  /** Who wrote the file's lines, from the timeline. */
  writers?: FileWriters;
  steps?: Step[];
  /** A mark was clicked: show the step that wrote its lines last. */
  onMark?: (step: number) => void;
}

/**
 * Viewer shows one file, whole or as a diff with unchanged regions collapsed,
 * highlighted in the system's light or dark theme. Cmd+F inside it is the
 * view's own search, which covers collapsed regions too.
 */
export function Viewer({ run, file, sides, mode, line, writers, steps, onMark }: Props) {
  const [s, setShown] = useState<Shown | { kind: "error"; message: string }>();
  const ref = useRef<HTMLDivElement>(null);
  const view = useRef<CodeView<Writers> | undefined>(undefined);
  // the view is built once per file and mode, so its callbacks read these late
  const late = useRef({ steps, onMark });
  late.current = { steps, onMark };

  const { before, after } = sides ?? runSides(run, file.status);
  const key = [before?.run, before?.side, after?.run, after?.side].join("\0");

  useEffect(() => {
    let live = true;
    setShown(undefined);
    const read = (r: Ref | null) => (r ? content(r.run, r.side, file.path) : null);
    Promise.all([read(before), read(after)])
      .then(([b, a]) => live && setShown(shown(file.status, b, a)))
      .catch((e: Error) => live && setShown({ kind: "error", message: e.message }));
    return () => {
      live = false;
    };
  }, [key, file.path, file.status]);

  useEffect(() => {
    if (!s || s.kind === "error") return;
    const it = item(file.path, s, file.status, writers);
    if (!it) return;
    const v = new CodeView<Writers>({
      diffStyle: mode,
      themeType: "system",
      theme: viewerThemes,
      // a line the address names may sit in a folded region, which scrolling
      // reaches only as the fold, so a view opened at a line starts unfolded
      expandUnchanged: line !== undefined,
      overflow: "scroll",
      renderAnnotation: (a) => mark(a.metadata.steps, late.current.steps, (n) => late.current.onMark?.(n)),
    });
    v.setup(ref.current!);
    v.setItems([it]);
    v.render(true);
    view.current = v;
    return () => {
      v.cleanUp();
      view.current = undefined;
    };
  }, [s, mode, line !== undefined, writers]);

  useEffect(() => {
    const v = view.current;
    if (!v || !line || !s || s.kind === "error") return;
    // a diff numbers its after side as additions; a whole file has one side
    const side = s.kind === "diff" ? ("additions" as const) : undefined;
    v.setSelectedLines({ id: file.path, range: { start: line.start, end: line.end, side, endSide: side } });
    v.scrollTo({ type: "line", id: file.path, lineNumber: line.start, side, align: "center" });
  }, [s, mode, line?.start, line?.end, writers]);

  if (!s) return <p class="note">loading {file.path}…</p>;
  if (s.kind === "error") return <p class="note bad">{s.message}</p>;
  if (s.kind === "binary") return <p class="note">binary file, {s.size} bytes</p>;
  if (s.kind === "missing") return <p class="note">{file.path} is on neither side</p>;
  return (
    <>
      {writers?.note && (
        <p class="note">A shell command or a formatter changed this file too, so some of its changed lines name no step.</p>
      )}
      <div class="viewer" ref={ref} />
    </>
  );
}

/** mark is the link under a span: the step that wrote it last, and the rest. */
function mark(writers: number[], steps: Step[] | undefined, onClick: (n: number) => void): HTMLElement {
  const { last, text } = markLabel(writers, steps);
  const b = document.createElement("button");
  b.type = "button";
  b.className = "mark";
  b.textContent = text;
  b.title = "Show this step in the timeline";
  b.addEventListener("click", () => onClick(last));
  return b;
}
