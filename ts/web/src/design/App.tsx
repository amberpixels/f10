import { signal } from "@preact/signals";
import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";

import { Button } from "../kit/Button";
import { EmptyState } from "../kit/EmptyState";
import { Facts } from "../kit/Facts";
import { Notice } from "../kit/Notice";
import { SearchField } from "../kit/SearchField";
import { Segmented } from "../kit/Segmented";
import { SidePanel } from "../kit/SidePanel";
import { navigate, onLink, rename, route } from "../router";
import { followScheme, scheme } from "../scheme";
import { Brand } from "../shell/Brand";
import { typing } from "../shell/keys";
import { PageHead } from "../shell/PageHead";
import { bodyOf, Document } from "../task/Document";
import { addressOf, inDesign, type View, viewOf } from "./address";
import { find, sections } from "./pages";
import { sourceOf, texts } from "./texts";
import { pageOf, tokensOf } from "./tokens";
import type { Page, Sample } from "./types";

/** Where the last link pressed in a sample leads. A sample goes nowhere. */
const ledTo = signal("");

/** inFrame reads the document's own address, because a sample app keeps the route for itself. */
const inFrame = () => viewOf({ path: location.pathname, q: new URLSearchParams(location.search) }).bare;

/** go opens a page of the stylebook in the view that is up. In a frame the page around it moves. */
function go(to: string) {
  // it alone knows how the page is looked at: a frame has one theme of the two
  if (inFrame()) return parent.postMessage({ design: to }, location.origin);
  const { page, at, sample } = viewOf(routeOf(to));
  const now = viewOf(route.peek());
  navigate(addressOf({ ...now, page, at, sample }));
}

const routeOf = (to: string) => {
  const url = new URL(to, location.origin);
  return { path: url.pathname, q: url.searchParams };
};

/**
 * onClick takes every link before the part it is in does. One to a page of the
 * stylebook opens it. A sample's own would leave for a page or a site that
 * does not exist. app says that the document holds the sample app, whose links it
 * follows itself.
 */
export function onClick(e: MouseEvent, app: boolean) {
  const a = (e.target as Element | null)?.closest?.("a");
  if (!a || a.dataset.own !== undefined) return;
  const url = new URL(a.href);
  const here = url.origin === location.origin;
  if (here && inDesign(url.pathname)) {
    if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
    e.preventDefault();
    return go(url.pathname + url.search);
  }
  // a link in the design's own text is a real one
  if ((here && app) || a.closest("[data-text]")) return;
  e.preventDefault();
  ledTo.value = here ? url.pathname + url.search : url.href;
}

/** useTheme draws the document in the address's theme, and in the system's with none. */
function useTheme(theme: View["theme"]) {
  useLayoutEffect(() => {
    if (theme === "" || theme === "both") return followScheme();
    document.documentElement.dataset.theme = theme;
    scheme.value = theme;
  }, [theme]);
}

function Nav({ now, find: q }: { now: Page | undefined; find: string }) {
  const word = q.trim().toLowerCase();
  const shown = sections
    .map((s) => ({ ...s, pages: s.pages.filter((p) => !word || `${p.title} ${p.code ?? ""} ${(p.kit ?? []).join(" ")}`.toLowerCase().includes(word)) }))
    .filter((s) => s.pages.length > 0);
  return (
    <nav class="d-nav" aria-label="Pages">
      {shown.map((s) => (
        <section key={s.slug}>
          <h2>{s.title}</h2>
          <ul>
            {s.pages.map((p) => (
              <li key={p.slug}>
                <a href={`/design/${s.slug}/${p.slug}`} aria-current={p === now ? "page" : undefined}>
                  {p.title}
                </a>
              </li>
            ))}
          </ul>
        </section>
      ))}
      {shown.length === 0 && <p class="f-muted">No page has that name.</p>}
    </nav>
  );
}

/** Finder is the list of pages with the field that finds one. Enter opens the first that is left. */
function Finder({ now, field }: { now: Page | undefined; field?: preact.RefObject<HTMLInputElement | null> }) {
  const [q, setQ] = useState("");
  const box = useRef<HTMLFormElement>(null);
  return (
    <form
      ref={box}
      class="d-finder"
      onSubmit={(e) => {
        e.preventDefault();
        const first = box.current?.querySelector<HTMLAnchorElement>(".d-nav a");
        if (q.trim() && first) go(first.pathname);
      }}
    >
      <SearchField label="Find a page" value={q} onInput={setQ} inputRef={field} />
      <Nav now={now} find={q} />
    </form>
  );
}

const THEMES = { light: "Light", dark: "Dark", both: "Both" };

function Switches({ view }: { view: View }) {
  const theme = THEMES[view.theme || scheme.value];
  return (
    <div class="d-switches">
      <Segmented
        label="Theme"
        options={Object.values(THEMES)}
        value={theme}
        onChange={(v) => rename(addressOf({ ...view, theme: v.toLowerCase() as View["theme"] }))}
      />
      <Segmented label="Width" options={["Full", "Phone"]} value={view.phone ? "Phone" : "Full"} onChange={(v) => rename(addressOf({ ...view, phone: v === "Phone" }))} />
    </div>
  );
}

/** Frames is one address in a frame per theme that is looked at. */
function Frames({ view, title, height, width, phone }: { view: View; title: string; height?: number; width?: number; phone?: boolean }) {
  const themes: ("light" | "dark")[] = view.theme === "both" ? ["light", "dark"] : [view.theme || scheme.value];
  const narrow = view.phone || phone;
  return (
    <div class={narrow ? "d-frames phone" : width ? "d-frames wide" : "d-frames"}>
      {themes.map((theme) => {
        const src = addressOf({ ...view, theme, phone: false, bare: true });
        const name = themes.length > 1 ? `${title}, ${theme}` : title;
        // keyed, because a frame whose address is changed adds a step to the browser's Back
        return <iframe key={src} src={src} title={name} style={{ height: height && `${height}px`, width: width && !narrow ? `${width}px` : undefined }} loading="lazy" />;
      })}
    </div>
  );
}

function Part({ title, children }: { title: string; children: preact.ComponentChildren }) {
  return (
    <section class="d-part">
      <h2>{title}</h2>
      {children}
    </section>
  );
}

function Drawn({ sample }: { sample: Sample }) {
  const Draw = sample.draw;
  return (
    <div class="d-sample" data-sample={sample.name}>
      <h3>{sample.name}</h3>
      <div class="d-stage">
        <Draw />
      </div>
    </div>
  );
}

/** useAt goes to the token the address names, once its page is drawn. */
function useAt(at: string) {
  useEffect(() => {
    if (!at) return;
    const el = document.getElementById(`token-${at}`);
    el?.scrollIntoView({ block: "center" });
    el?.focus({ preventScroll: true });
  }, [at]);
}

function Tokens({ sheets }: { sheets: string[] }) {
  return (
    <ul class="d-tokens">
      {tokensOf(sheets).map((t) => (
        <li key={t}>
          {pageOf(t) === "colour" && <span class="d-dot" style={{ background: `var(--${t})` }} />}
          <a href={`/design/foundations/${pageOf(t)}?at=${t}`}>{t}</a>
        </li>
      ))}
    </ul>
  );
}

/** Content is a page below its title: the design's words, every state, and what the part is made of. */
export function Content({ page, view }: { page: Page; view: View }) {
  useAt(view.at);
  const Draw = page.draw;
  const text = page.text && texts[page.text];
  const [use] = Object.entries(page.use ?? {});
  const samples: Sample[] = [...(use && !page.frames ? [{ name: "In use", draw: use[1] }] : []), ...(page.samples ?? [])];
  const picked = samples.find((s) => s.name === view.sample) ?? samples[0];
  const frame = (s: Sample) => <Frames view={{ ...view, sample: s.name, at: "" }} title={`${page.title}: ${s.name}`} height={s.height} width={s.width} phone={page.phoneOnly} />;
  return (
    <div class="d-content">
      {text && (
        <div data-text>
          <Document text={bodyOf(text)} />
        </div>
      )}
      {page.file && (
        <p class="f-muted">
          {page.code && (
            <>
              In the code it is <code>{page.code}</code>.{" "}
            </>
          )}
          It is in <code>ts/web/src/{page.file}</code>.
        </p>
      )}
      {Draw && <Draw />}
      {page.frames === "one" && picked && (
        <Part title="States">
          {samples.length > 1 && (
            <div class="d-states">
              <Segmented label="State" options={samples.map((s) => s.name)} value={picked.name} onChange={(sample) => rename(addressOf({ ...view, sample }))} />
            </div>
          )}
          {frame(picked)}
        </Part>
      )}
      {page.frames === "all" && (
        <Part title="States">
          {samples.map((s) => (
            <div key={s.name} class="d-sample">
              <h3>{s.name}</h3>
              {frame(s)}
            </div>
          ))}
        </Part>
      )}
      {!page.frames && samples.length > 0 && (
        <Part title="States">
          {samples.map((s) => (
            <Drawn key={s.name} sample={s} />
          ))}
        </Part>
      )}
      {page.keys && (
        <Part title="Keys">
          <Facts rows={page.keys} />
        </Part>
      )}
      {use && (
        <Part title="Code">
          {/* it takes the focus, or a keyboard could not scroll a long line */}
          <pre class="d-code" tabIndex={0} aria-label={`Code of ${page.title}`}>
            {sourceOf(use[0])}
          </pre>
        </Part>
      )}
      {page.sheets && tokensOf(page.sheets).length > 0 && (
        <Part title="Tokens">
          <Tokens sheets={page.sheets} />
        </Part>
      )}
    </div>
  );
}

/** Led says where the link just pressed in a sample leads. */
function Led() {
  return (
    <div class="d-led">
      {ledTo.value && (
        <Notice
          action={
            <Button kind="quiet" onClick={() => (ledTo.value = "")}>
              Close
            </Button>
          }
        >
          A sample's link goes nowhere. This one leads to <code>{ledTo.value}</code>
        </Notice>
      )}
    </div>
  );
}

/** Bare is what a frame holds: the page's content, or one sample that fills it. */
export function Bare({ view }: { view: View }) {
  useTheme(view.theme);
  const page = find(view.page);
  if (!page) return null;
  const sample = page.frames && page.samples?.find((s) => s.name === view.sample);
  if (sample) {
    const Draw = sample.draw;
    return (
      <>
        <Draw />
        <Led />
      </>
    );
  }
  return (
    <main class="d-bare">
      <Content page={page} view={view} />
      <Led />
    </main>
  );
}

/** Stylebook is the list of pages and the one that is open. */
export function Stylebook() {
  const view = viewOf(route.value);
  const page = find(view.page);
  const [listed, setListed] = useState(false);
  const field = useRef<HTMLInputElement>(null);
  const main = useRef<HTMLElement>(null);
  const before = useRef(page);
  useTheme(view.theme);

  useEffect(() => {
    document.title = page ? `${page.title} - f10 stylebook` : "f10 stylebook";
    document.querySelector("aside .d-nav [aria-current]")?.scrollIntoView?.({ block: "nearest" });
    // a sample may take the focus as it is drawn, and the page then opens at it
    const taken = !!document.activeElement?.closest(".d-stage");
    if (taken) scrollTo(0, 0);
    if (before.current === page && !taken) return;
    before.current = page;
    ledTo.value = "";
    setListed(false);
    if (!view.at) main.current?.querySelector<HTMLElement>("h1")?.focus({ preventScroll: true });
  }, [page]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "/" || e.defaultPrevented || e.ctrlKey || e.metaKey || e.altKey || typing(e.target as Element | null)) return;
      e.preventDefault();
      // on a phone the field is in the list's panel, which gives it the focus
      if (field.current?.offsetParent) field.current.focus();
      else setListed(true);
    };
    const onMessage = (e: MessageEvent) => {
      const to = (e.data as { design?: unknown } | null)?.design;
      if (e.origin === location.origin && typeof to === "string" && inDesign(routeOf(to).path)) go(to);
    };
    document.addEventListener("keydown", onKey);
    addEventListener("message", onMessage);
    return () => {
      document.removeEventListener("keydown", onKey);
      removeEventListener("message", onMessage);
    };
  }, []);

  // a page whose samples stand in frames of their own is drawn here, and only they change
  const framed = page && !page.frames && (view.phone || view.theme === "both");
  return (
    <div class="d-book" onClick={onLink}>
      <header class="f-frame d-band">
        <a href="/design" aria-label="Stylebook, first page">
          <Brand />
        </a>
        <b>Stylebook</b>
        <span class="d-pages">
          <Button onClick={() => setListed(true)}>Pages</Button>
        </span>
        <a class="end" href="/" data-own>
          Back to f10
        </a>
      </header>
      <div class="d-cols">
        <aside>
          <Finder now={page} field={field} />
        </aside>
        <main ref={main}>
          {page ? (
            <>
              <PageHead title={page.title}>
                <Switches view={view} />
              </PageHead>
              {framed ? (
                <div class="d-whole">
                  <Frames view={view} title={page.title} />
                </div>
              ) : (
                <Content key={view.page} page={page} view={view} />
              )}
            </>
          ) : (
            <>
              <PageHead title="No such page" />
              <EmptyState title="The stylebook has no page at this address">Pick one from the list, or find it by its name.</EmptyState>
            </>
          )}
          <Led />
        </main>
      </div>
      <SidePanel title="Pages" open={listed} onClose={() => setListed(false)}>
        <Finder now={page} />
      </SidePanel>
    </div>
  );
}

