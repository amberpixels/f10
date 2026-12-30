import { useEffect, useMemo, useState } from "preact/hooks";

import { Finder } from "../kit/Finder";
import type { PickRow } from "../kit/PickList";
import { openedLast } from "../opened";
import { hrefTo, project, taskTitle } from "../store";
import { noteOf, rowsOf, useTaskSearch } from "../task/search";
import { leave } from "../unsent";
import { canFind, closeFinder, finderOpen } from "./finder";
import { placeNow } from "./pages";

/** TaskFinder finds a task of the project from any page and opens its page. It stays mounted, so that closing gives the focus back. */
export function TaskFinder() {
  const open = finderOpen.value && canFind();
  const root = project.value;
  const [text, setText] = useState("");
  // the text Enter was pressed for before its rows were in
  const [early, setEarly] = useState("");
  const search = useTaskSearch(root, text, open);
  const { shown, settled } = search;
  const place = placeNow();
  const up = place.page === "task" ? place.task.toUpperCase() : "";

  useEffect(() => {
    if (open) return;
    setText("");
    setEarly("");
  }, [open]);

  // read as it opens, because another tab may have opened a task since
  const recent = useMemo(
    () =>
      open
        ? openedLast(root)
            .filter((t) => t.id.toUpperCase() !== up)
            .slice(0, 8)
            .map((t) => ({ id: t.id, title: taskTitle(root, t.id) || t.title }))
        : [],
    [open, root, up],
  );
  const typed = text.trim() !== "";
  const rows = !typed ? recent : shown ? rowsOf(shown) : [];

  const pick = (row: PickRow) => {
    if (row.act) return search.ask();
    // first, so that a question about unsent text is asked where the text is
    closeFinder();
    const to = hrefTo(root, { page: "task", task: row.id });
    if (to && row.id.toUpperCase() !== up) leave(to);
  };
  const enter = (row?: PickRow) => {
    if (!settled) {
      setEarly(text);
      search.hurry();
    } else if (row && !row.off) pick(row);
  };

  useEffect(() => {
    if (!early || !settled) return;
    setEarly("");
    if (early === text && rows[0]) enter(rows[0]);
  }, [early, settled, text]);

  const nothing = typed ? "" : "Type an id or words of a title.";
  return (
    <Finder
      label="Find a task"
      placeholder="An id or words of a title"
      open={open}
      onClose={closeFinder}
      text={text}
      onInput={setText}
      rows={rows}
      head={!typed && recent.length > 0 ? "Opened last" : undefined}
      note={typed ? shown && noteOf(shown) : recent.length === 0 && nothing}
      onPick={pick}
      onEnter={enter}
    />
  );
}
