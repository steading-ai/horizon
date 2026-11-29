import { useMemo, useState } from "react";

import { renderMarkdown, safeScheme } from "../lib/markdown";

/** Markdown shows a body rendered safely: no raw HTML, only safe links, nothing loaded. */
export function Markdown({ text, className }: { text: string; className?: string }) {
  const html = useMemo(() => renderMarkdown(text), [text]);
  // renderMarkdown escapes raw HTML and admits only safe link schemes, so
  // its output is inert by construction (lib/markdown.ts).
  return <div className={className ? `markdown ${className}` : "markdown"} dangerouslySetInnerHTML={{ __html: html }} />;
}

/**
 * UriText shows a URI as text a person can copy. Only an http, https, or
 * mailto URI is also a link; any other scheme, such as ssh: or skift:, is
 * never handed to the browser to resolve (docs/ux.md §6).
 */
export function UriText({ uri }: { uri: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <span className="uri">
      {safeScheme(uri) ? (
        <a href={uri} rel="noopener noreferrer nofollow" target="_blank">
          <code>{uri}</code>
        </a>
      ) : (
        <code>{uri}</code>
      )}{" "}
      <button
        type="button"
        className="link-button"
        onClick={() => {
          void navigator.clipboard.writeText(uri).then(
            () => {
              setCopied(true);
            },
            () => {
              setCopied(false);
            },
          );
        }}
      >
        {copied ? "Copied" : "Copy"}
        <span className="visually-hidden"> {uri}</span>
      </button>
    </span>
  );
}
