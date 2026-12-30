import type { ComponentChildren } from "preact";
import { useEffect, useRef, useState } from "preact/hooks";

import type { DashboardTheme } from "../../../gen/f10/v1/projects_pb";
import { message } from "../api";
import { Notice } from "../kit/Notice";
import { Skeleton } from "../kit/Skeleton";
import { navigate } from "../router";
import { scheme } from "../scheme";
import { dateIn } from "../day";
import type { Listing } from "../now/read";
import { openFinder } from "../shell/finder";
import { hrefTo, projectAt } from "../store";
import { actionsOf, templateCall, type TemplateCall } from "./actions";
import { dayData, dayOf } from "./dayData";
import type { ReadFile } from "./look";
import { nowData } from "./nowData";
import "./template.css";
import { drawn, TOKENS } from "./theme";
import { cssRefs, dirOf, FRAME_PATH, HANDSHAKE, isRelative, normalize, type FrameFile, type FrameTheme, type FromFrame, type ToFrame } from "./protocol";

/** The versions of the data this client can produce, the newest last. */
export const DATA_VERSIONS = [1, 2];

/** What one template may bring in all, so a large one cannot exhaust a phone's tab. */
export const MAX_TEMPLATE_BYTES = 24 << 20;

/** How long the frame has to say it drew the template. */
export const READY_MS = 8000;

/** The template's files, ready to hand to the frame. */
export type Bundle = { version: number; html: string; base: string; files: Record<string, FrameFile> };

/** A Mismatch is a template written for a version of the data this client cannot produce. */
export class Mismatch extends Error {}

/**
 * loadTemplate reads a page's template and every file it names by a
 * relative path. Those are its scripts, stylesheets and images, and what
 * the stylesheets name. A file that is missing, or one outside the
 * web directory, fails the load with its name.
 */
export async function loadTemplate(name: string, read: ReadFile, parallel = 4): Promise<Bundle> {
  const page = await read(name);
  const html = new TextDecoder().decode(page.bytes);
  const doc = new DOMParser().parseFromString(html, "text/html");

  const declared = doc.querySelector('meta[name="f10-data"]')?.getAttribute("content")?.trim() ?? "";
  const version = Number(declared);
  if (!declared) {
    throw new Mismatch(
      `The template does not say which version of the data it reads. Add <meta name="f10-data" content="${DATA_VERSIONS.at(-1)}"> to its head.`,
    );
  }
  if (!DATA_VERSIONS.includes(version)) {
    throw new Mismatch(
      `The template reads version ${declared} of the data, and this f10 web gives version ${DATA_VERSIONS.join(" or ")}.`,
    );
  }

  const base = dirOf(name);
  const want: string[] = [];
  const add = (src: string | null, from: string) => {
    if (!src || !isRelative(src)) return;
    const file = normalize(src, from);
    if (!file) throw new Error(`${src} leads outside the web directory`);
    if (!want.includes(file)) want.push(file);
  };
  doc.querySelectorAll("script[src]").forEach((s) => add(s.getAttribute("src"), base));
  doc.querySelectorAll('link[rel~="stylesheet" i][href]').forEach((l) => add(l.getAttribute("href"), base));
  doc.querySelectorAll("img[src]").forEach((i) => add(i.getAttribute("src"), base));
  doc.querySelectorAll("style").forEach((s) => cssRefs(s.textContent ?? "", base).forEach((f) => add(f, "")));

  const files: Record<string, FrameFile> = {};
  let total = page.bytes.length;
  let next = 0;
  const worker = async () => {
    while (next < want.length) {
      const file = want[next++];
      const got = await read(file);
      total += got.bytes.length;
      if (total > MAX_TEMPLATE_BYTES) throw new Error(`The template's files are over ${MAX_TEMPLATE_BYTES >> 20} MiB in all.`);
      files[file] = got;
      // a stylesheet's own images and fonts come with it
      if (got.type.startsWith("text/css")) cssRefs(new TextDecoder().decode(got.bytes), dirOf(file)).forEach((f) => add(f, ""));
    }
  };
  await Promise.all(Array.from({ length: Math.max(1, parallel) }, worker));
  return { version, html, base, files };
}

/** A Link carries messages to a frame and back. */
export type Link = (
  frame: HTMLIFrameElement,
  receive: (m: FromFrame) => void,
  left: () => void,
) => { post: (m: ToFrame) => void; close: () => void };

/**
 * channel hands the frame one end of a private channel once its document
 * has loaded. A second load means the frame left its document, which ends
 * the link.
 */
export const channel: Link = (frame, receive, left) => {
  const ch = new MessageChannel();
  const queue: ToFrame[] = [];
  let open = false;
  ch.port1.onmessage = (e: MessageEvent<FromFrame>) => receive(e.data);
  const onLoad = () => {
    if (open) {
      left();
      return;
    }
    open = true;
    // the frame has no origin, so no origin can be named for it
    frame.contentWindow?.postMessage(HANDSHAKE, "*", [ch.port2]);
    for (const m of queue.splice(0)) ch.port1.postMessage(m);
  };
  frame.addEventListener("load", onLoad);
  return {
    post: (m) => (open ? ch.port1.postMessage(m) : queue.push(m)),
    close: () => {
      frame.removeEventListener("load", onLoad);
      ch.port1.close();
    },
  };
};

/**
 * coloursNow is every colour token as the page draws it now, so a template
 * matches the page whether or not the project set a colour.
 */
export function coloursNow(theme: DashboardTheme | undefined): Record<string, string> {
  const drawn = getComputedStyle(document.documentElement);
  const out: Record<string, string> = {};
  for (const t of TOKENS) {
    const value = drawn.getPropertyValue(`--${t}`).trim() || theme?.colors[t] || "";
    if (value) out[t] = value;
  }
  return out;
}

type Phase = { is: "loading" } | { is: "running" } | { is: "mismatch"; why: string } | { is: "failed"; why: string };

/**
 * NowTemplate draws a project's own page for Now, or for a saved Day, in a frame that holds
 * no token and reaches no network. It makes each change the template asks
 * for on its behalf. perform is unset for a caller who may not change Now,
 * and for a saved Day. builtin is the built-in page, drawn under a notice when the template
 * was written for another version of the data. It also stands in, with none,
 * where a saved Day meets a template of version 2, which has no date.
 */
export function NowTemplate(props: {
  project: string;
  template: string;
  listing: Listing;
  /** now is the page's clock. Version 1 names the date, which moves on at midnight. */
  now: number;
  theme: DashboardTheme | undefined;
  read: ReadFile;
  perform?: (call: TemplateCall) => Promise<void>;
  builtin: ComponentChildren;
  builtinHref?: string;
  link?: Link;
}) {
  const { project, template, listing, now, theme, read, perform } = props;
  const [bundle, setBundle] = useState<Bundle | null>(null);
  const [phase, setPhase] = useState<Phase>({ is: "loading" });
  const [height, setHeight] = useState(0);
  const frame = useRef<HTMLIFrameElement>(null);
  const post = useRef<((m: ToFrame) => void) | null>(null);
  const themed = useRef("");
  const live = useRef({ listing, now, perform });
  live.current = { listing, now, perform };

  /** look is the theme to send, null when the frame has it already. */
  const look = (): FrameTheme | null => {
    const now: FrameTheme = { colors: coloursNow(theme), scheme: scheme.peek() };
    const key = JSON.stringify(now);
    if (key === themed.current) return null;
    themed.current = key;
    return now;
  };
  const data = (version: number) => {
    const { listing: l, now: at, perform: may } = live.current;
    const actions = may ? actionsOf(version, !!l.calendar) : [];
    // the id where there is one, as a template has always been given it
    const id = projectAt(project)?.id ?? project;
    return version === 1 ? dayData(id, dayOf(l, at), actions) : nowData(id, l, actions);
  };
  const dateless = !!listing.saved && bundle?.version !== 1;

  useEffect(() => {
    let gone = false;
    setBundle(null);
    setPhase({ is: "loading" });
    loadTemplate(template, read)
      .then((b) => !gone && setBundle(b))
      .catch((e) => {
        if (gone) return;
        setPhase(e instanceof Mismatch ? { is: "mismatch", why: e.message } : { is: "failed", why: message(e) });
      });
    return () => {
      gone = true;
    };
  }, [project, template]);

  useEffect(() => {
    if (!bundle || dateless || !frame.current) return;
    let over = false;
    let close = () => {};
    const fail = (why: string) => {
      if (over) return;
      over = true;
      clearTimeout(timer);
      post.current = null;
      // nothing more is read from a template that failed
      close();
      setPhase({ is: "failed", why });
    };
    const timer = setTimeout(() => fail("The template gave no sign of life."), READY_MS);

    const receive = (m: FromFrame) => {
      if (over || !m || typeof m !== "object") return;
      switch (m.kind) {
        case "ready":
          clearTimeout(timer);
          setPhase({ is: "running" });
          return;
        case "error":
          fail(String(m.message || "The template failed."));
          return;
        case "height":
          if (Number.isFinite(m.px) && m.px > 0) setHeight(Math.min(m.px, 20000));
          return;
        case "open": {
          // only a task the template was given: it names no address of its own
          const want = String(m.task ?? "").toUpperCase();
          const task = live.current.listing.tasks.map((t) => t.task?.id ?? "").find((t) => t !== "" && t.toUpperCase() === want);
          const to = task && hrefTo(project, { page: "task", task });
          if (to) navigate(to);
          return;
        }
        case "find":
          openFinder();
          return;
        case "act": {
          const id = Number(m.id);
          const answer = (error?: string) => link.post({ kind: "result", id, ok: !error, error });
          const call = templateCall(bundle.version, String(m.name), m.args, !!live.current.listing.calendar);
          if (typeof call === "string") return answer(call);
          const run = live.current.perform;
          if (!run) return answer("Nothing can be changed from here.");
          run(call).then(
            () => answer(),
            (e) => answer(message(e)),
          );
        }
      }
    };

    const link = (props.link ?? channel)(frame.current, receive, () => fail("The template left its page."));
    close = link.close;
    post.current = link.post;
    themed.current = "";
    link.post({
      kind: "init",
      version: bundle.version,
      html: bundle.html,
      base: bundle.base,
      files: bundle.files,
      theme: look()!,
      data: data(bundle.version),
    });
    return () => {
      over = true;
      clearTimeout(timer);
      post.current = null;
      link.close();
    };
  }, [bundle]);

  // a change made here, on another device or on the host reaches the template as new data
  const date = bundle?.version === 1 && !listing.saved && !listing.calendar ? dateIn("", now) : "";
  useEffect(() => {
    if (bundle && phase.is === "running") post.current?.({ kind: "data", data: data(bundle.version) });
  }, [listing, date, !!perform, phase.is]);

  // after the page's own colours changed, so the frame never gets the old set
  const redrawn = drawn.value;
  useEffect(() => {
    if (phase.is !== "running" || !post.current) return;
    const now = look();
    if (now) post.current({ kind: "theme", theme: now });
  }, [redrawn, phase.is]);

  if (phase.is === "mismatch") {
    return (
      <>
        <Notice tone="warn" fix="The built-in page is shown instead.">
          {phase.why}
        </Notice>
        {props.builtin}
      </>
    );
  }
  if (bundle && dateless) return <>{props.builtin}</>;
  if (phase.is === "failed") {
    return (
      <Notice tone="bad" action={<a href={props.builtinHref}>Show the built-in page</a>}>
        The project's page did not work: {phase.why}
      </Notice>
    );
  }
  return (
    <>
      {phase.is === "loading" && <Skeleton of="tasks" head label="Loading the project's page" />}
      {bundle && (
        <iframe
          ref={frame}
          class="f-template"
          // the daemon's policy isolates the frame's own document, and this holds any document the frame goes to next
          sandbox="allow-scripts"
          src={FRAME_PATH}
          title="The project's page"
          style={height ? { height: `${height}px` } : undefined}
        />
      )}
    </>
  );
}
