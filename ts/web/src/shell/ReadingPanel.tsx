import type { RefObject } from "preact";
import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";

import { EmptyState } from "../kit/EmptyState";
import { Skeleton } from "../kit/Skeleton";
import { type Address, isOver, readLink } from "../places";
import { keysOf, over, rename, renameOver, pageNow, trail } from "../router";
import { askNamed, projectNamed } from "../store";
import { TextProject } from "../task/Document";
import { ArtifactView } from "../views/Artifact";
import { AuditView } from "../views/Audit";
import { ExplainView } from "../views/Explain";
import { TaskBrief } from "../views/TaskBrief";
import { rememberTitle } from "./reading";
import { SurfaceContext } from "./surface";

/** useReading is the thing the address names over the page, null for none. A name no panel shows is dropped from the address. */
export function useReading(): Address | null {
  const at = over.value ? readLink(over.value) : null;
  const known = !!at?.name && isOver(at.place);
  useEffect(() => {
    if (!at || known) return;
    over.value = "";
    rename(pageNow());
  }, [over.value]);
  return known ? at : null;
}

/** Thing is one document or task, by its address. */
function Thing({ at }: { at: Address }) {
  const { name, place } = at;
  const root = projectNamed(name);
  const [none, setNone] = useState("");
  useEffect(() => {
    if (!root) void askNamed(name).then(setNone);
  }, [root, name]);
  if (!root) return none ? <EmptyState title="It could not be opened">{none}</EmptyState> : <Skeleton of="text" rows={12} />;
  const drawn =
    place.page === "file" ? (
      <ArtifactView root={root} task={place.task} kind={place.kind} name={place.name} />
    ) : place.page === "audit" ? (
      <AuditView project={root} name={place.name} />
    ) : place.page === "explain" ? (
      <ExplainView project={root} name={place.name} />
    ) : place.page === "run" ? (
      <ExplainView project={root} name="" run={place.run} />
    ) : place.page === "task" ? (
      <TaskBrief root={root} task={place.task} />
    ) : null;
  return <TextProject.Provider value={root}>{drawn}</TextProject.Provider>;
}

/** focusTitle gives the focus to the panel's title, when what had it is out of sight. */
export const focusTitle = (drawer?: Element | null) => drawer?.querySelector<HTMLElement>("header h2")?.focus({ preventScroll: true });

/** nameOfPlace is what a thing is called until it says so itself. */
export const nameOfPlace = ({ place: p }: Address) => ("name" in p ? p.name : "task" in p ? p.task : "An explain");

/**
 * Reading is what the panel shows of the things opened one after another. The
 * earlier ones stay as they were, out of sight, so that going back finds each
 * with its open rows, its text and its place. After a reload only the last is
 * there, and an earlier one is read anew. replaces says the panel was open
 * already with something else, so nothing gives the focus to its title.
 */
export function Reading({ body, replaces, onTitle }: { body: RefObject<HTMLElement | null>; replaces: boolean; onTitle: (at: string, title: string) => void }) {
  const at = over.value;
  const keys = keysOf(trail.value, at);
  const shown = keys.at(-1)!;
  const kept = useRef(new Set<string>());
  kept.current = new Set(keys.filter((k) => k === shown || kept.current.has(k)));

  const places = useRef(new Map<string, number>());
  const now = useRef(shown);
  const scroller = () => body.current?.closest<HTMLElement>(".f-drawer");
  useEffect(() => {
    const el = scroller();
    const on = () => places.current.set(now.current, el!.scrollTop);
    el?.addEventListener("scroll", on);
    return () => el?.removeEventListener("scroll", on);
  }, []);
  useLayoutEffect(() => {
    const el = scroller();
    if (!replaces || !el) return;
    el.scrollTop = 0;
    focusTitle(el);
  }, []);
  useLayoutEffect(() => {
    if (now.current === shown) return;
    now.current = shown;
    const el = scroller();
    if (!el) return;
    el.scrollTop = places.current.get(shown) ?? 0;
    // what had the focus is out of sight now
    focusTitle(el);
  }, [shown]);

  return (
    <>
      {keys.map((key, i) => {
        const address = i < trail.value.length ? trail.value[i].at : at;
        return (
          kept.current.has(key) && (
            <div key={key} class="f-thing" hidden={key !== shown} inert={key !== shown}>
              <SurfaceContext.Provider
                value={{
                  over: true,
                  shown: key === shown,
                  inside: key,
                  title: (text) => {
                    rememberTitle(address, text);
                    onTitle(address, text);
                  },
                  rename: renameOver,
                }}
              >
                <Thing at={readLink(address)} />
              </SurfaceContext.Provider>
            </div>
          )
        );
      })}
    </>
  );
}
