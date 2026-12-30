import { create } from "@bufbuild/protobuf";

import { DayOutSchema, DaySchema, type Day } from "../../gen/f10/v1/day_pb";
import type { NowEditedSchema } from "../../gen/f10/v1/events_pb";
import type { Now } from "../../gen/f10/v1/now_pb";
import type { MessageInitShape } from "@bufbuild/protobuf";
import { dateIn } from "./day";
import { api } from "./store";

/** One change a person makes to Now. */
export type NowChange = MessageInitShape<typeof NowEditedSchema>["change"];

const zoneHere = () => Intl.DateTimeFormat().resolvedOptions().timeZone;

/**
 * dayOf is Now as the page draws it: a Day of this moment, with what
 * finished lately ahead of the open tasks. A project's template reads the
 * same shape.
 */
export function dayOf(now: Now, at = Date.now()): Day {
  const zone = zoneHere();
  return create(DaySchema, {
    date: dateIn(zone, at),
    zone,
    saved: now.tasks.length + now.finished.length + now.held.length > 0,
    editable: true,
    groups: now.groups,
    tasks: [...now.finished, ...now.tasks],
    leftOut: now.held.filter((h) => !h.putOff).map((h) => create(DayOutSchema, { task: h.task, reason: h.reason, yours: true })),
    next: now.next,
    checkedAt: now.checkedAt,
    checkError: now.checkError,
    earlier: now.lastDay,
    candidates: now.candidates,
    candidatesMore: now.candidatesMore,
    handOrder: now.handOrder,
    teammates: now.teammates,
  });
}

const drawn = (now: Now | undefined) => (now ? dayOf(now) : undefined);

/** readNow reads Now, asking the host first with check. */
export const readNow = async (project: string, check: boolean) => drawn((await api.now.getNow({ project, check })).now);

/** editNow saves one change, about task unless it is an order. */
export const editNow = async (project: string, task: string, change: NowChange) => drawn((await api.now.editNow({ project, edit: { task, change } })).now);

/** addToNow puts a task in Now as the person's own choice. */
export const addToNow = (project: string, task: string) => editNow(project, task, { case: "added", value: { task } });

/** putOff takes a task off Now, to the top of the candidates. */
export const putOff = async (project: string, task: string, reason: string) => drawn((await api.now.putOff({ project, task, reason })).now);
