import { create } from "@bufbuild/protobuf";

import { DayTaskState, type Day } from "../../gen/f10/v1/day_pb";
import { NowHeldSchema, NowSchema, type Now } from "../../gen/f10/v1/now_pb";

/** nowOf is Now with a drawn day's tasks: what GetNow answers in a test and in the stylebook, for a page that should draw that day. */
export function nowOf(day: Partial<Day>): Now {
  const tasks = day.tasks ?? [];
  return create(NowSchema, {
    groups: day.groups,
    tasks: tasks.filter((t) => t.state !== DayTaskState.FINISHED),
    finished: tasks.filter((t) => t.state === DayTaskState.FINISHED),
    next: day.next,
    handOrder: day.handOrder,
    candidates: day.candidates,
    candidatesMore: day.candidatesMore,
    teammates: day.teammates,
    lastDay: day.earlier,
    held: day.leftOut?.map((o) => create(NowHeldSchema, { task: o.task, reason: o.reason })),
  });
}
