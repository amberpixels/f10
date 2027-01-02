import { cap } from "../task/progress";
import "./dayblocks.css";
import { DayKey, FinishedMark, shortOf, titleOf } from "./DayKey";
import { columnsOf, drawnAs, isTight, type Item, itemsOf, stepsOf, widthOf } from "./order";
import { finishedWord, type Listing } from "./read";

/**
 * DayBlocks is the open tasks as steps. Blocks of one step can go together, each as
 * big as its task. Steps that do not fit go on in the next row, and so do a
 * step's own columns.
 */
export function DayBlocks(props: { listing: Listing; project: string; items?: Item[]; finishedHref?: string }) {
  const { listing, project } = props;
  const items = props.items ?? itemsOf(listing);
  const done = listing.finishedCount;
  const word = finishedWord(listing);
  if (items.length === 0 && done === 0) return null;
  const steps = stepsOf(items);
  const tight = isTight(steps);
  return (
    <ol class="f-waves" aria-label="Merge order in steps">
      {done > 0 && (
        <li class="done">
          <span class="wn">{cap(word)}</span>
          <FinishedMark count={done} word={word} href={props.finishedHref} />
        </li>
      )}
      {steps.map((step) => {
        const columns = columnsOf(step.items, tight);
        return (
          <li key={step.items[0].id} style={`--n:${widthOf(columns)}`}>
            <span class="wn" title={step.name}>
              {step.name}
            </span>
            <div class="f-blocks">
              {columns.map((c) => (
                <div key={c.items[0].id} class="col" style={`--n:${c.wide ? 2 : 1}`}>
                  {c.items.map((x) => {
                    const size = drawnAs(x, tight);
                    return (
                      <DayKey key={x.id} item={x} project={project} class={`blk ${size.toLowerCase()}`}>
                        <span class="hd">
                          <span class="num">{x.n}</span>
                          <span class="id">{x.id}</span>
                        </span>
                        <span class="tt">{size === "S" ? shortOf(x, project) : titleOf(x, project)}</span>
                      </DayKey>
                    );
                  })}
                </div>
              ))}
            </div>
          </li>
        );
      })}
    </ol>
  );
}
