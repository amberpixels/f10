/** mac says the keyboard has a Command key. */
export const mac = () => /Mac|iPhone|iPad/.test(navigator.platform);

/** keyOf is the shortcut a press names. On a layout with no Latin letters, the key's place decides. */
export function keyOf(e: KeyboardEvent): string {
  const place = /^Key([A-Z])$/.exec(e.code)?.[1];
  const latin = /^[\x20-\x7e]$/.test(e.key);
  return !latin && place && e.key.length === 1 ? place : e.key.toUpperCase();
}

const TEXT = "input:not([type=checkbox], [type=radio]), textarea, [contenteditable]";

/**
 * isFind says a press is Cmd+K or Ctrl+K, which opens the finder from anywhere.
 * On a Mac, Ctrl+K in a text field deletes to the end of the line, so there it stays with the field.
 */
export function isFind(e: KeyboardEvent): boolean {
  if (e.isComposing || e.altKey || e.shiftKey || e.metaKey === e.ctrlKey || keyOf(e) !== "K") return false;
  return !(e.ctrlKey && mac() && (e.target as Element | null)?.closest?.(TEXT));
}
