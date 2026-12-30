import { useState } from "preact/hooks";

import { message, P } from "../api";
import { Button } from "../kit/Button";
import { Field } from "../kit/Field";
import { Notice } from "../kit/Notice";
import { writeAddress } from "../places";
import { caller, can } from "../session";
import { api, opening, setProject } from "../store";
import { leave } from "../unsent";
import { landing, switchPlace } from "./pages";
import { switcherOpen } from "./ProjectSwitcher";
import "./typedproject.css";

/** TypedProject opens a project by its name, its id or its path, for a session that has no list to pick from. */
export function TypedProject() {
  const [typed, setTyped] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const open = async (want: string) => {
    // a token that gets no names opens what was typed, at an address without it
    if (!can(caller.value, P.resolve)) {
      setProject(want);
      switcherOpen.value = false;
      return leave(writeAddress("", landing()) ?? "/");
    }
    setBusy(true);
    setError("");
    try {
      const { project, choices } = await api.projects.resolveProject({ project: want });
      switcherOpen.value = false;
      if (project) leave(writeAddress(project.slug, switchPlace()) ?? "/");
      else opening.value = { is: "which", name: want, choices };
    } catch (e) {
      setError(message(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <form
      class="f-typed"
      onSubmit={(e) => {
        e.preventDefault();
        if (typed.trim()) void open(typed.trim());
      }}
    >
      <Field label="Project" hint="Its name, its id, or the path of its checkout." placeholder="github.com/owner/repo" mono value={typed} onInput={setTyped} />
      {error && <Notice tone="bad">The project was not opened: {error}</Notice>}
      <Button type="submit" disabled={!typed.trim()} busy={busy} busyLabel="Opening">
        Open project
      </Button>
    </form>
  );
}
