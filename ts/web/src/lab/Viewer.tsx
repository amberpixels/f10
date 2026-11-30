import { CodeView, getFiletypeFromFileName, parseDiffFromFile, type CodeViewItem } from "@pierre/diffs";
import { useEffect, useRef, useState } from "preact/hooks";

import { content, type LabFile } from "./api";
import { bundledLanguages } from "./langs";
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

function item(path: string, s: Shown): CodeViewItem<undefined> | null {
  const file = { name: path.split("/").pop()!, lang: lang(path) };
  if (s.kind === "diff") {
    return {
      id: path,
      type: "diff",
      fileDiff: parseDiffFromFile({ ...file, contents: s.before }, { ...file, contents: s.after }),
    };
  }
  if (s.kind === "file") return { id: path, type: "file", file: { ...file, contents: s.text } };
  return null;
}

interface Props {
  run: string;
  file: LabFile;
  mode: ViewMode;
  /** A line of the after side to scroll to and select. */
  line?: number;
}

/**
 * Viewer shows one file, whole or as a diff with unchanged regions collapsed,
 * highlighted in the system's light or dark theme. Cmd+F inside it is the
 * view's own search, which covers collapsed regions too.
 */
export function Viewer({ run, file, mode, line }: Props) {
  const [s, setShown] = useState<Shown | { kind: "error"; message: string }>();
  const ref = useRef<HTMLDivElement>(null);
  const view = useRef<CodeView<undefined> | undefined>(undefined);

  useEffect(() => {
    let live = true;
    setShown(undefined);
    const side = (want: boolean, which: "before" | "after") => (want ? content(run, which, file.path) : null);
    Promise.all([side(file.status !== "added", "before"), side(file.status !== "deleted", "after")])
      .then(([b, a]) => live && setShown(shown(file.status, b, a)))
      .catch((e: Error) => live && setShown({ kind: "error", message: e.message }));
    return () => {
      live = false;
    };
  }, [run, file.path, file.status]);

  useEffect(() => {
    if (!s || s.kind === "error") return;
    const it = item(file.path, s);
    if (!it) return;
    const v = new CodeView<undefined>({
      diffStyle: mode,
      themeType: "system",
      theme: viewerThemes,
      // a line the address names may sit in a folded region, which scrolling
      // reaches only as the fold, so a view opened at a line starts unfolded
      expandUnchanged: line !== undefined,
      overflow: "scroll",
    });
    v.setup(ref.current!);
    v.setItems([it]);
    v.render(true);
    view.current = v;
    return () => {
      v.cleanUp();
      view.current = undefined;
    };
  }, [s, mode, line !== undefined]);

  useEffect(() => {
    const v = view.current;
    if (!v || !line || !s || s.kind === "error") return;
    // a diff numbers its after side as additions; a whole file has one side
    const side = s.kind === "diff" ? ("additions" as const) : undefined;
    v.setSelectedLines({ id: file.path, range: { start: line, end: line, side } });
    v.scrollTo({ type: "line", id: file.path, lineNumber: line, side, align: "center" });
  }, [s, mode, line]);

  if (!s) return <p class="note">loading {file.path}…</p>;
  if (s.kind === "error") return <p class="note bad">{s.message}</p>;
  if (s.kind === "binary") return <p class="note">binary file, {s.size} bytes</p>;
  if (s.kind === "missing") return <p class="note">{file.path} is on neither side</p>;
  return <div class="viewer" ref={ref} />;
}
