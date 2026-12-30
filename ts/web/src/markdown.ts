import MarkdownIt from "markdown-it";

// Raw HTML stays off, so a plan or a finding cannot put markup in the page.
const md = new MarkdownIt({ html: false, linkify: true, breaks: false });

const defaultLink =
  md.renderer.rules.link_open ?? ((tokens, i, opts, _env, self) => self.renderToken(tokens, i, opts));

md.renderer.rules.link_open = (tokens, i, opts, env, self) => {
  tokens[i].attrSet("target", "_blank");
  tokens[i].attrSet("rel", "noopener noreferrer");
  return defaultLink(tokens, i, opts, env, self);
};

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

/** renderMarkdown is src as HTML. On a page with a title of its own, titled puts the text's title a step below it. */
export function renderMarkdown(src: string, titled = false): string {
  return md.render(src, { titled });
}
