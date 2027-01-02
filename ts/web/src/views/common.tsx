import type { FollowedSource } from "../../../gen/f10/v1/events_pb";
import { ago, clockTime } from "../format";
import { Notice } from "../kit/Notice";
import "./common.css";
import { failing, sources } from "../store";

/** sourceLine says what is wrong with a failing source, and when it is read again. */
export function sourceLine(s: FollowedSource, now = Date.now()): string {
  const last = s.answeredAt ? `Showing what it said ${ago(s.answeredAt, now)}.` : "It has not been read yet.";
  if (s.limitedUntil) return `The ${s.name} is rate limited until ${clockTime(s.limitedUntil)}. ${last}`;
  return `The ${s.name} was not read: ${s.error.replace(/\.$/, "")}. ${last} It is read again by itself.`;
}

/** SourceNotice is one line per failing source of the project, and nothing while every source answers. */
export function SourceNotice() {
  const bad = sources.value.filter(failing);
  if (bad.length === 0) return null;
  return (
    <div class="f-notices">
      {bad.map((s) => (
        <Notice key={s.name} tone="warn">
          {sourceLine(s)}
        </Notice>
      ))}
    </div>
  );
}
