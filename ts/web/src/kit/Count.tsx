import "./count.css";
import "./tone.css";

/** Count is how many things a page holds, nothing at zero. label says of what, to a screen reader. you is for the questions that wait for the person. */
export function Count({ n, label, you }: { n: number; label: string; you?: boolean }) {
  if (n <= 0) return null;
  return (
    <span class={you ? "f-count you" : "f-count"}>
      {n}
      <span class="f-sr"> {label}</span>
    </span>
  );
}
