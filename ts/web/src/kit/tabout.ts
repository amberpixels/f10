type Props = { id?: unknown; onKeyDown?: unknown };

/**
 * tabOut is an open list's key handler. Tab closes the list and goes on from
 * its key, as in the browser's own select. Zag alone holds Tab inside the list.
 */
export function tabOut(content: Props, trigger: Props, setOpen: (open: boolean) => void) {
  return (e: KeyboardEvent) => {
    if (e.key !== "Tab") return (content.onKeyDown as (e: KeyboardEvent) => void)(e);
    document.getElementById(String(trigger.id))?.focus();
    setOpen(false);
  };
}
