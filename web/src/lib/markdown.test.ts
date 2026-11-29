import { describe, expect, it } from "vitest";

import { renderMarkdown, safeScheme } from "./markdown";

describe("rendering Markdown", () => {
  it("shows raw HTML as text, never as markup", () => {
    const html = renderMarkdown('<script>alert(1)</script>\n\n<img src="https://example.invalid/x.png" onerror="alert(1)">');
    expect(html).not.toContain("<script");
    expect(html).not.toContain("<img");
    expect(html).toContain("&lt;script&gt;");
  });

  it("makes links only of http, https, and mailto, inert and new-tab", () => {
    const html = renderMarkdown("[a](https://example.invalid/a) [b](javascript:alert(1)) [c](ssh://host/x) [d](mailto:x@example.invalid) [e](data:text/html,x)");
    expect(html).toContain('<a href="https://example.invalid/a" rel="noopener noreferrer nofollow" target="_blank">a</a>');
    expect(html).toContain('href="mailto:x@example.invalid"');
    expect(html).not.toMatch(/href="javascript/);
    expect(html).not.toMatch(/href="(ssh|data)/);
    expect(html).toContain("[b](javascript:alert(1))");
  });

  it("loads no image, showing its text instead", () => {
    const html = renderMarkdown("![a chart](https://example.invalid/chart.png)");
    expect(html).toBe("<p>a chart</p>\n");
  });

  it("keeps ordinary Markdown", () => {
    expect(renderMarkdown("**bold** and `code`")).toBe("<p><strong>bold</strong> and <code>code</code></p>\n");
  });
});

describe("a URI's scheme", () => {
  it("is safe to follow only for http, https, and mailto", () => {
    expect(safeScheme("https://example.invalid")).toBe(true);
    expect(safeScheme("MAILTO:x@example.invalid")).toBe(true);
    expect(safeScheme("ssh://host")).toBe(false);
    expect(safeScheme("skift:horizon#3")).toBe(false);
    expect(safeScheme("javascript:alert(1)")).toBe(false);
  });
});
