type Props = { id?: unknown; onKeyDown?: unknown };

/**
 * tabOut is an open list's key handler. Zag holds Tab inside the list; with
 * this, Tab closes it and goes on from its key, as in the browser's own select.
 */
export function tabOut(content: Props, trigger: Props, setOpen: (open: boolean) => void) {
  return (e: KeyboardEvent) => {
    if (e.key !== "Tab") return (content.onKeyDown as (e: KeyboardEvent) => void)(e);
    document.getElementById(String(trigger.id))?.focus();
    setOpen(false);
  };
}
