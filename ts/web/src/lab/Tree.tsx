import { FileTree, type FileTreeRowDecoration, type GitStatusEntry } from "@pierre/trees";
import { useEffect, useRef } from "preact/hooks";

import type { LabFile } from "./api";

/** statusEntries marks each changed file for the tree; an unchanged file has no mark. */
export function statusEntries(files: LabFile[]): GitStatusEntry[] {
  return files.flatMap((f) => (f.status === "unchanged" ? [] : [{ path: f.path, status: f.status }]));
}

interface Props {
  files: LabFile[];
  selected?: string;
  onOpen: (path: string) => void;
  /** A mark drawn after a file's name, such as which compared run touched it. */
  decorate?: (path: string) => FileTreeRowDecoration | null;
}

/**
 * Tree is the run's files, the after tree plus the deleted ones so they can
 * still be opened, each marked by its status, with the tree's own search.
 */
export function Tree({ files, selected, onOpen, decorate }: Props) {
  const ref = useRef<HTMLDivElement>(null);
  const tree = useRef<FileTree | undefined>(undefined);
  const open = useRef(onOpen);
  open.current = onOpen;
  const mark = useRef(decorate);
  mark.current = decorate;

  useEffect(() => {
    const paths = new Set(files.map((f) => f.path));
    const t = new FileTree({
      paths: [...paths],
      gitStatus: statusEntries(files),
      search: true,
      flattenEmptyDirectories: true,
      initialExpansion: files.length > 300 ? 1 : "open",
      renderRowDecoration: ({ item }) => (item.kind === "file" ? (mark.current?.(item.path) ?? null) : null),
      onSelectionChange: (sel) => {
        const p = sel[sel.length - 1];
        if (p && paths.has(p)) open.current(p);
      },
    });
    t.render({ containerWrapper: ref.current! });
    tree.current = t;
    return () => {
      t.cleanUp();
      tree.current = undefined;
    };
  }, [files]);

  // a file opened from the palette, search or the address is selected here too
  useEffect(() => {
    const t = tree.current;
    const item = selected ? t?.getItem(selected) : null;
    if (!t || !item || item.isSelected()) return;
    for (const p of t.getSelectedPaths()) t.getItem(p)?.deselect();
    item.select();
    t.scrollToPath(selected!, { focus: false });
  }, [selected, files]);

  return <div class="tree" ref={ref} />;
}
