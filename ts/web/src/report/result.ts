import type { Report } from "./types";

/** result is a run's outcome in a word. A void run saw the answer, so its checks say nothing. */
export function result(r: Report): string {
  if (r.void) return "VOID";
  return r.pass ? "pass" : "FAIL";
}

export function resultClass(r: Report): string {
  if (r.void) return "void";
  return r.pass ? "ok" : "bad";
}
