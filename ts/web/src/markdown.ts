import MarkdownIt from "markdown-it";

// Raw HTML stays off, so a plan or a finding cannot put markup in the page.
const md = new MarkdownIt({ html: false, linkify: true, breaks: false });

/** A LinkLook is how a link of a text is drawn. Each part is markup but href and hint. */
export type LinkLook = {
  href: string;
  /** The link leaves the page, and opens in a new tab. Any other is a task the text mentions, which opens over the page. */
  out: boolean;
  hint?: string;
  before?: string;
  /** Takes the place of the link's words. */
  name?: string;
  after?: string;
};

/**
 * LookOf says how to draw the link to href, whose words are words, "" for one
 * that shows its bare address. Undefined leaves the link as markdown draws it.
 */
export type LookOf = (href: string, words: string) => LinkLook | undefined;

const defaultLink =
  md.renderer.rules.link_open ?? ((tokens, i, opts, _env, self) => self.renderToken(tokens, i, opts));

const escape = md.utils.escapeHtml;

const opening = (l: LinkLook) =>
  `<a class="f-link" href="${escape(l.href)}"${l.out ? ' target="_blank" rel="noopener noreferrer"' : ' data-opens="over"'}${l.hint ? ` title="${escape(l.hint)}"` : ""}>${l.before ?? ""}`;
const closing = (l: LinkLook) => `${l.after ?? ""}</a>`;

md.renderer.rules.link_open = (tokens, i, opts, env, self) => {
  const end = tokens.findIndex((t, n) => n > i && t.type === "link_close");
  const inside = tokens.slice(i + 1, end);
  const words = inside.map((t) => String(t.content)).join("");
  const to = String(tokens[i].attrGet("href") ?? "");
  // a picture has words and a frame of its own
  const look = end > 0 && !inside.some((t) => t.type === "image") ? (env?.lookOf as LookOf | undefined)?.(to, bare(words, to) ? "" : words) : undefined;
  if (look) {
    tokens[end].meta = look;
    if (look.name === undefined) return `${opening(look)}<span class="w">`;
    for (const t of inside) Object.assign(t, { type: "text", content: "" });
    return `${opening(look)}<span class="w">${look.name}`;
  }
  tokens[i].attrSet("target", "_blank");
  tokens[i].attrSet("rel", "noopener noreferrer");
  return defaultLink(tokens, i, opts, env, self);
};

md.renderer.rules.link_close = (tokens, i, opts, _env, self) =>
  tokens[i].meta ? `</span>${closing(tokens[i].meta as LinkLook)}` : self.renderToken(tokens, i, opts);

/** bare says a link's words are its address, however it was written. */
function bare(words: string, href: string): boolean {
  const plain = (s: string) => {
    try {
      return decodeURI(s).trim().replace(/\/$/, "");
    } catch {
      return s.trim().replace(/\/$/, "");
    }
  };
  return plain(words) === plain(href);
}

for (const rule of ["heading_open", "heading_close"]) {
  md.renderer.rules[rule] = (tokens, i, opts, env, self) => {
    if (env?.titled && tokens[i].tag === "h1") tokens[i].tag = "h2";
    return self.renderToken(tokens, i, opts);
  };
}

const defaultImage = md.renderer.rules.image!;

// The page's policy loads no picture from another site, so one is a link that
// names it, or its words alone where it stands in a link already.
md.renderer.rules.image = (tokens, i, opts, env, self) => {
  const src = tokens[i].attrGet("src")?.toString() ?? "";
  if (src.startsWith("data:")) return defaultImage(tokens, i, opts, env, self);
  const words = md.utils.escapeHtml(`Image: ${tokens[i].content || src.split("/").pop() || "with no name"}`);
  const depth = tokens.slice(0, i).reduce((n, t) => n + (t.type === "link_open" ? 1 : t.type === "link_close" ? -1 : 0), 0);
  if (depth > 0 || !/^https?:\/\//i.test(src)) return words;
  return `<a href="${md.utils.escapeHtml(src)}" target="_blank" rel="noopener noreferrer">${words}</a>`;
};

/**
 * renderMarkdown is src as HTML. On a page with a title of its own, titled
 * puts the text's title a step below it. lookOf draws its links.
 */
export function renderMarkdown(src: string, titled = false, lookOf?: LookOf): string {
  return md.render(src, { titled, lookOf });
}

/** renderLine is a line of plain words as HTML, with each address in it drawn as a link. */
export function renderLine(text: string, lookOf: LookOf): string {
  let out = "";
  let from = 0;
  for (const m of md.linkify.match(text) ?? []) {
    const look = /^https?:/i.test(m.schema) ? lookOf(m.url, "") : undefined;
    if (!look) continue;
    out += `${escape(text.slice(from, m.index))}${opening(look)}<span class="w">${look.name ?? escape(m.raw)}</span>${closing(look)}`;
    from = m.lastIndex;
  }
  return out + escape(text.slice(from));
}
