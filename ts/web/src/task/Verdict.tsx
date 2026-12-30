import type { CardVerdict } from "../../../gen/f10/v1/artifacts_pb";
import { Fold } from "../kit/Fold";
import "../kit/tone.css";
import { LinkedText } from "./Document";
import { cap } from "./progress";
import "./rows.css";

const TONES: Record<string, string> = { proceed: "f-ok", "proceed with changes": "f-warn", rethink: "f-warn", stop: "f-bad" };

/** Verdict is the judge's word, what was judged, what came of it, and why. */
export function Verdict({ verdict: v, href }: { verdict: CardVerdict; href?: string }) {
  return (
    <div class="f-verdict">
      <p>
        {v.verdict ? (
          <b class={TONES[v.verdict.toLowerCase()] ?? "f-muted"}>{cap(v.verdict)}</b>
        ) : (
          <>The verdict could not be read. {href && <a href={href}>Open the file</a>}</>
        )}
        <span class="f-small f-muted"> {[v.judged && `on the ${v.judged}`, v.done].filter(Boolean).join(", ")}</span>
      </p>
      {v.reason && (
        <p>
          <LinkedText text={cap(v.reason)} />
        </p>
      )}
    </div>
  );
}

/** Verdicts is the last verdict, with the ones before it folded. The card lists them from the first. */
export function Verdicts({ verdicts, href }: { verdicts: CardVerdict[]; href: (v: CardVerdict) => string | undefined }) {
  const [last, ...before] = [...verdicts].reverse();
  if (!last) return null;
  return (
    <>
      <Verdict verdict={last} href={href(last)} />
      {before.length > 0 && (
        <Fold summary={`${before.length} earlier ${before.length === 1 ? "verdict" : "verdicts"}`}>
          {before.map((v, i) => (
            <Verdict key={v.file?.name ?? i} verdict={v} href={href(v)} />
          ))}
        </Fold>
      )}
    </>
  );
}
