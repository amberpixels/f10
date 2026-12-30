import type { ComponentChildren } from "preact";
import { useEffect, useState } from "preact/hooks";

import { type FixDiff, FixPlace, type GetFindingFixResponse } from "../../../gen/f10/v1/artifacts_pb";
import { message } from "../api";
import { Button } from "../kit/Button";
import { Fold } from "../kit/Fold";
import { Icon } from "../kit/Icon";
import { Diff } from "./Diff";

function Sha({ sha, url }: { sha: string; url?: string }) {
  const short = <span class="mono">{sha.slice(0, 7)}</span>;
  if (!url) return short;
  return (
    <a href={url} target="_blank" rel="noopener noreferrer">
      {short} <Icon name="out" size={12} />
      <span class="f-sr"> (opens in a new tab)</span>
    </a>
  );
}

/** Where says which commit holds the fix now, and how it relates to the one recorded. */
function Where({ fix }: { fix: GetFindingFixResponse }): ComponentChildren {
  const now = <Sha sha={fix.commit} url={fix.url} />;
  const was = fix.recorded && <Sha sha={fix.recorded} />;
  const wait = fix.pushed ? "" : " No branch on origin has it.";
  switch (fix.place) {
    case FixPlace.RECORDED:
      return (
        <>
          Fixed in {now}.{wait}
        </>
      );
    case FixPlace.REWRITTEN:
      return (
        <>
          Fixed in {now}, which replaced {was} when the branch was rewritten.{wait}
        </>
      );
    case FixPlace.LANDED:
      return was ? (
        <>
          Fixed in {was}, and landed with the whole task in {now}.{wait}
        </>
      ) : (
        <>
          Its own commit was not recorded. The whole task landed in {now}.{wait}
        </>
      );
    default:
      return was ? <>Fixed in {was}, which no branch holds any more. No commit that replaced it was found.</> : <>No commit is recorded for this fix.</>;
  }
}

function Change({ diff, landed }: { diff: FixDiff; landed: boolean }) {
  const notes = [
    landed && "This is everything the task changed in these files, because the fix's own commit is not here.",
    diff.whole && "The commit changed none of the files this finding names, so this is all it changed.",
    diff.sinceReview && "This starts at the uncommitted work the review read.",
    diff.truncated && "The change is long, and is cut at its end.",
    diff.others.length > 0 && `The commit also changed ${diff.others.join(", ")}.`,
  ].filter(Boolean);
  return (
    <Fold summary="Show the change">
      {notes.length > 0 && <p class="f-muted">{notes.join(" ")}</p>}
      {diff.text ? <Diff text={diff.text} /> : <p>The commit changed nothing.</p>}
    </Fold>
  );
}

/**
 * FixCommit is the commit that holds a finding's fix, asked for when the
 * finding is opened. Where the page may not ask, it is the recorded sha alone.
 */
export function FixCommit({ commit, read }: { commit: string; read?: () => Promise<GetFindingFixResponse> }) {
  const [got, setGot] = useState<{ fix?: GetFindingFixResponse; error?: string }>({});
  const [again, setAgain] = useState(0);
  const may = !!read;

  useEffect(() => {
    if (!read) return;
    let gone = false;
    read().then(
      (fix) => !gone && setGot({ fix }),
      (e) => !gone && setGot({ error: message(e) }),
    );
    return () => {
      gone = true;
    };
    // read is a new function on every draw, and the commit is what it depends on
  }, [commit, again, may]);

  if (!may) return commit ? <p>Fixed in {<Sha sha={commit} />}.</p> : null;
  if (got.error)
    return (
      <div role="alert">
        <p>Its commit was not read: {got.error}</p>
        <Button
          kind="quiet"
          onClick={() => {
            setGot({});
            setAgain((n) => n + 1);
          }}
        >
          Look again
        </Button>
      </div>
    );
  if (!got.fix) return <p class="f-muted">Looking for its commit</p>;
  const { diff, place } = got.fix;
  return (
    <div>
      <p>
        <Where fix={got.fix} />
      </p>
      {diff && <Change diff={diff} landed={place === FixPlace.LANDED && diff.commit === got.fix.commit} />}
    </div>
  );
}
