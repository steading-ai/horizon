import MarkdownIt from "markdown-it";

/**
 * Markdown renders a body as ADR-005 allows: raw HTML is shown as text,
 * only http, https, and mailto links become links, and images are not
 * loaded, because nothing a record says is ever fetched (docs/ux.md §6).
 */
const md = new MarkdownIt({ html: false, linkify: false, typographer: false });
// An image is shown as its alt text, so nothing is loaded.
md.renderer.rules.image = (tokens, idx) => md.utils.escapeHtml(tokens[idx]?.content ?? "");

const safe = /^(https?:|mailto:)/i;
md.validateLink = (url) => safe.test(url.trim());

const openLink = md.renderer.rules.link_open ?? ((tokens, idx, options, _env, self) => self.renderToken(tokens, idx, options));
md.renderer.rules.link_open = (tokens, idx, options, env, self) => {
  const token = tokens[idx];
  if (token) {
    token.attrSet("rel", "noopener noreferrer nofollow");
    token.attrSet("target", "_blank");
  }
  return openLink(tokens, idx, options, env, self);
};

/** renderMarkdown is a body as inert HTML. */
export function renderMarkdown(text: string): string {
  return md.render(text);
}

/** safeScheme reports whether a URI may be a link: http, https, or mailto. */
export function safeScheme(uri: string): boolean {
  return safe.test(uri.trim());
}
