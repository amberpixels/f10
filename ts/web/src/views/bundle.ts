import { P } from "../api";
import { caller, can } from "../session";
import { api } from "../store";
import type { BundleActions } from "../task/Bundle";

/**
 * bundleActions is a bundle's calls in project, undefined where the caller
 * may not make them. lead is the bundle a task is added to, "" for none.
 * done runs after each call, so the page reads itself again.
 */
export function bundleActions(project: string, lead: string, done: () => void): BundleActions | undefined {
  const c = caller.value;
  if (!can(c, P.signOff)) return undefined;
  const then = <T,>(p: Promise<T>) =>
    p.then((r) => {
      done();
      return r;
    });
  return {
    give: (task, on) => then(api.bundle.signOff({ project, task, change: { case: "given", value: on } })),
    needs: (task, who) => then(api.bundle.signOff({ project, task, change: { case: "needs", value: who } })),
    add:
      lead && can(c, P.editBundle)
        ? (task) => then(api.bundle.editBundle({ project, lead, change: { case: "add", value: task } }))
        : undefined,
  };
}
