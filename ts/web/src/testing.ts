import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";

import { type KnownProject, KnownProjectSchema } from "../../gen/f10/v1/projects_pb";
import { projects, projectsRead } from "./store";

/** known is a project as the daemon lists it, at /code/<name>, or at /<owner>/<name> with an owner of its own. */
export function known(name: string, owner = ""): KnownProject {
  const id = `github.com/${owner || "acme"}/${name}`;
  return create(KnownProjectSchema, { id, name, slug: owner ? `${owner}-${name}` : name, checkout: `/${owner || "code"}/${name}` });
}

/** knowing puts projects in the list as if the daemon had answered. */
export function knowing(...list: KnownProject[]) {
  projects.value = list;
  projectsRead.value = "ok";
}

/** resolving answers as the daemon's ResolveProject does, over the projects list holds at that time. */
export const resolving = (list: () => KnownProject[]) => async ({ project: want }: { project?: string }) => {
  const forms = (p: KnownProject) => [p.slug, p.name, p.id, p.checkout];
  const under = (p: KnownProject) => !!want?.startsWith(`${p.checkout}.`);
  const fit = list().filter((p) => forms(p).includes(want ?? "") || under(p));
  if (fit.length === 0) throw new ConnectError(`no project is called ${want}`, Code.NotFound);
  return fit.length > 1 ? { choices: fit } : { project: fit[0], choices: [] };
};
