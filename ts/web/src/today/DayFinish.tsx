import { CardActionKind, type TaskCard } from "../../../gen/f10/v1/artifacts_pb";
import type { FinishPreview } from "../../../gen/f10/v1/runs_pb";
import type { Refusal } from "../api";
import { KeyLink } from "../kit/Button";
import { FinishView } from "../task/FinishPanel";
import type { TaskLike } from "../task/links";

/** A Finishing is a finish somebody is looking at or has sent. The page holds it, since the call can outlive its row. */
export type Finishing = {
  task: string;
  card: TaskCard | null;
  preview: FinishPreview | null;
  /** What the finish would do is being read. */
  looking: boolean;
  /** The finish is sent and has not answered. */
  busy: boolean;
  error: Refusal | null;
};

/** offers says whether the task's card offers an action. */
export const offers = (card: TaskCard, kind: CardActionKind) => card.actions.some((a) => a.kind === kind);

/** insteadOf is what the panel says where the card lets nobody finish the task from here. */
function insteadOf(card: TaskCard | null) {
  if (!card || offers(card, CardActionKind.FINISH)) return undefined;
  if (!offers(card, CardActionKind.OPEN_PR)) return { title: "This cannot finish here", text: "Finish it from a terminal." };
  return {
    title: "Only a person merges in this project",
    text: "Merge it on its host, then finish the task here to clean up.",
    key: card.pr?.url && (
      <KeyLink href={card.pr.url} size="large" out>
        Open PR
      </KeyLink>
    ),
  };
}

/** DayFinish is the confirmation of a finish on Today, for one the page holds. */
export function DayFinish(props: {
  finishing: Finishing;
  project: string;
  waits: TaskLike[];
  handoff?: string;
  onConfirm: () => void;
  onLook: () => void;
  onClose: () => void;
}) {
  const { finishing: f, ...rest } = props;
  return (
    <FinishView
      {...rest}
      look={{ preview: f.preview, looking: f.looking, busy: f.busy, errors: [f.error] }}
      label={`Finish ${f.task}`}
      instead={insteadOf(f.card)}
    />
  );
}
