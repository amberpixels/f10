import { useState } from "preact/hooks";

import type { TaskRef } from "../../../gen/f10/v1/tasks_pb";
import { message } from "../api";
import { api } from "../store";
import { useUnsent } from "../unsent";
import { Section, TaskLink } from "./common";

export function Capture({ project }: { project: string }) {
  const [title, setTitle] = useState("");
  const [body, setBody] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [made, setMade] = useState<TaskRef | null>(null);
  useUnsent(!!(title.trim() || body.trim()));

  async function submit(e: Event) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const res = await api.tasks.createTask({ project, title, body });
      setMade(res.task ?? null);
      setTitle("");
      setBody("");
    } catch (err) {
      setError(message(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Section title="Capture a task">
      {made && (
        <p class="ok">
          Created <TaskLink task={made} project={project} />
          {made.url && (
            <>
              {" · "}
              <a href={made.url} target="_blank" rel="noopener noreferrer">
                open it in the tracker
              </a>
            </>
          )}
        </p>
      )}
      <form class="card form" onSubmit={submit}>
        <label>
          Title
          <input value={title} onInput={(e) => setTitle((e.target as HTMLInputElement).value)} required />
        </label>
        <label>
          Body (markdown)
          <textarea value={body} rows={8} onInput={(e) => setBody((e.target as HTMLTextAreaElement).value)} />
        </label>
        {error && <p class="error">{error}</p>}
        <button type="submit" disabled={busy || !title.trim() || !project.trim()}>
          {busy ? "Creating…" : "Create task"}
        </button>
      </form>
    </Section>
  );
}
