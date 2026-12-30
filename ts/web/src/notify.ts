import { signal } from "@preact/signals";

import type { Ask } from "../../gen/agents/v1/asks_pb";

function permission(): NotificationPermission | "unsupported" {
  return typeof Notification === "undefined" ? "unsupported" : Notification.permission;
}

export const notifyState = signal(permission());

/** enableNotifications asks once; a browser only allows it from a tap. */
export async function enableNotifications() {
  if (typeof Notification === "undefined") return;
  notifyState.value = await Notification.requestPermission();
}

/** askTitle heads an ask's notification: the task's name first where one
 * is known, then its id, as every page writes a task. run is the skill of one with no task. */
export function askTitle(task: string | undefined, title: string, run = ""): string {
  if (!task) return run ? `The ${run} asks` : "An agent asks";
  return title ? `${title} (${task}) asks` : `${task} asks`;
}

/**
 * notifyAsk shows a new ask through the service worker, so it also shows
 * from a background tab, and opens the ask's inbox when tapped.
 */
export async function notifyAsk(ask: Ask, inbox: string, taskName = "") {
  if (permission() !== "granted") return;
  const title = askTitle(ask.labels.task, taskName, ask.labels.run);
  const opts: NotificationOptions = {
    body: ask.questions.map((q) => q.text).join("\n") || ask.text,
    tag: `ask-${ask.id}`,
    data: { url: inbox },
  };
  const reg = "serviceWorker" in navigator ? await navigator.serviceWorker.getRegistration() : undefined;
  if (reg) await reg.showNotification(title, opts);
  else new Notification(title, opts);
}
