import { DayKey, FinishedMark, shortOf, titleOf } from "./DayKey";
import "./mergerail.css";
import { type Item, itemsOf, type Size, stopsOf } from "./order";
import { finishedWord, type Listing } from "./read";

/** A stop's share of the row, by its task's size. */
const SHARE: Record<Size, number> = { S: 0.85, M: 1.25, L: 1.5, XL: 1.7 };
const SHARED_STOP = 1.7;
const SHARED_STOP_BRIEF = 1.9;
const MERGED_STOP = 0.8;

/**
 * MergeRail is the open tasks as a line, a key per task in merge order, as big as
 * its task. Stops that do not fit go on in the next row.
 */
export function MergeRail(props: { listing: Listing; project: string; items?: Item[]; finishedHref?: string }) {
  const { listing, project } = props;
  const items = props.items ?? itemsOf(listing);
  const done = listing.finishedCount;
  const word = finishedWord(listing);
  if (items.length === 0 && done === 0) return null;
  const { stops, brief } = stopsOf(items);
  const share = (stop: Item[]) => (stop.length === 1 ? SHARE[stop[0].size] : brief ? SHARED_STOP_BRIEF : SHARED_STOP);
  return (
    <ol class="f-line" aria-label="Merge order">
      {done > 0 && (
        <li style={`--w:${MERGED_STOP}`}>
          <span class="rl">
            <FinishedMark count={done} word={word} href={props.finishedHref} />
          </span>
          <span class="lb f-muted" aria-hidden="true">
            {word}
          </span>
        </li>
      )}
      {stops.map((stop) => (
        <li key={stop[0].id} style={`--w:${share(stop)}`}>
          <span class="rl">
            {stop.map((x) => (
              <DayKey key={x.id} item={x} project={project} class={`k ${x.size.toLowerCase()}`}>
                {x.n}
              </DayKey>
            ))}
          </span>
          {/* the key's own name says all of this */}
          <span class="lbs" aria-hidden="true">
            {stop.map((x) => (
              <span key={x.id} class={stop.length > 1 ? "lb one" : "lb"}>
                <i>{x.id}</i>
                {!brief && x.size !== "S" && <b class="full">{titleOf(x, project)}</b>}
                <b class="short">{shortOf(x, project)}</b>
              </span>
            ))}
          </span>
        </li>
      ))}
    </ol>
  );
}
