export interface Option {
  value: string;
  /** What is shown, the value when left out. */
  label?: string;
  hint?: string;
  /** Options beside each other with one group stand under its name. */
  group?: string;
  /** It cannot be picked. The hint says why. */
  disabled?: boolean;
}

export type Choice = string | Option;

/** option is a choice with its label filled in. */
export function option(c: Choice): Option & { label: string } {
  return typeof c === "string" ? { value: c, label: c } : { ...c, label: c.label ?? c.value };
}

/** matches says whether text holds every word of query, in any order and any case. HasWords in cli/internal/textx is the same rule for the daemon. */
export function matches(text: string, query: string): boolean {
  const t = text.toLowerCase();
  return query
    .toLowerCase()
    .split(/\s+/)
    .every((w) => t.includes(w));
}
