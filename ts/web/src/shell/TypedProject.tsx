import { useState } from "preact/hooks";

import { Button } from "../kit/Button";
import { Field } from "../kit/Field";
import { leave } from "../unsent";
import { switchHref } from "./pages";
import { switcherOpen } from "./ProjectSwitcher";
import "./typedproject.css";

/** TypedProject opens a project by its id or its path, for a session that has no list to pick from. */
export function TypedProject() {
  const [id, setId] = useState("");
  return (
    <form
      class="f-typed"
      onSubmit={(e) => {
        e.preventDefault();
        if (!id.trim()) return;
        switcherOpen.value = false;
        leave(switchHref(id.trim()));
      }}
    >
      <Field label="Project" hint="Its id, or the path of its checkout." placeholder="github.com/owner/repo" mono value={id} onInput={setId} />
      <Button type="submit" disabled={!id.trim()}>
        Open project
      </Button>
    </form>
  );
}
