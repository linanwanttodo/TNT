import { describe, expect, it } from "vitest";

import { looksLikeDiff } from "./diff.js";
import { renderDiffLines, renderInline, renderMarkdown } from "./markdown.js";

describe("renderMarkdown blocks", () => {
  it("renders a fenced block with its language and escapes its body", () => {
    expect(renderMarkdown("```ts\nconst a = 1 < 2;\n```")).toBe(
      '<pre class="code"><code class="language-ts">const a = 1 &lt; 2;</code></pre>',
    );
  });

  it("renders an unclosed fence to the end of the text", () => {
    expect(renderMarkdown("```\nline\n")).toBe(
      '<pre class="code"><code>line</code></pre>',
    );
  });

  it("colours a diff block line by line", () => {
    const html = renderMarkdown("```diff\n--- a/x\n+++ b/x\n-old\n+new\n```");
    expect(html).toContain('<span class="diff-meta">--- a/x</span>');
    expect(html).toContain('<span class="diff-del">-old</span>');
    expect(html).toContain('<span class="diff-add">+new</span>');
  });

  it("colours a fence that is a diff without saying so", () => {
    const html = renderMarkdown("```\n@@ -1,1 +1,1 @@\n-a\n+b\n```");
    expect(html).toContain('<pre class="code diff">');
  });

  it("renders headings, rules, quotes and lists", () => {
    const html = renderMarkdown(
      "## Title\n\n---\n\n> quoted\n\n- one\n- two\n\n1. first\n",
    );
    expect(html).toContain("<h2>Title</h2>");
    expect(html).toContain("<hr>");
    expect(html).toContain("<blockquote><p>quoted</p></blockquote>");
    expect(html).toContain("<ul><li>one</li><li>two</li></ul>");
    expect(html).toContain("<ol><li>first</li></ol>");
  });

  it("joins wrapped paragraph lines into one paragraph", () => {
    expect(renderMarkdown("one\ntwo\n\nthree")).toBe(
      "<p>one two</p>\n<p>three</p>",
    );
  });

  it("keeps a wrapped list item with its bullet", () => {
    expect(renderMarkdown("- one\n  continued\n- two")).toBe(
      "<ul><li>one continued</li><li>two</li></ul>",
    );
  });
});

describe("renderMarkdown escaping", () => {
  it("escapes markup typed into a message", () => {
    const html = renderMarkdown('<script>alert("x")</script>');
    expect(html).not.toContain("<script");
    expect(html).toContain("&lt;script&gt;");
  });

  it("escapes an HTML attribute break out of an image tag", () => {
    expect(renderMarkdown('<img src=x onerror="alert(1)">')).not.toContain(
      "<img",
    );
  });

  it("escapes characters inside inline code", () => {
    expect(renderMarkdown("use `<script>` here")).toContain(
      "<code>&lt;script&gt;</code>",
    );
  });

  it("does not turn a javascript link into an anchor", () => {
    const html = renderInline("[click](javascript:alert(1))");
    expect(html).not.toContain("<a ");
    expect(html).toContain("[click](javascript:alert(1))");
  });
});

describe("renderInline", () => {
  it("renders bold, italic and strikethrough", () => {
    expect(renderInline("**b** *i* ~~s~~")).toBe(
      "<strong>b</strong> <em>i</em> <del>s</del>",
    );
  });

  it("renders an http link with a target and no referrer", () => {
    expect(renderInline("see [docs](https://example.com/a?b=1&c=2)")).toBe(
      'see <a href="https://example.com/a?b=1&amp;c=2" rel="noreferrer noopener" target="_blank">docs</a>',
    );
  });

  it("keeps a code span from being read as emphasis", () => {
    expect(renderInline("`**not bold**`")).toBe("<code>**not bold**</code>");
  });
});

describe("diff detection", () => {
  it("recognises a git header or a hunk", () => {
    expect(looksLikeDiff("diff --git a/x b/x\nindex 1..2")).toBe(true);
    expect(looksLikeDiff("@@ -1,2 +1,2 @@\n-a\n+b")).toBe(true);
  });

  it("recognises a file header pair", () => {
    expect(looksLikeDiff("--- a/x\n+++ b/x\n text")).toBe(true);
  });

  it("does not treat ordinary command output as a diff", () => {
    expect(looksLikeDiff("total 8\ndrwxr-xr-x 2 root root")).toBe(false);
    expect(looksLikeDiff("rm -rf build")).toBe(false);
  });

  it("strips terminal colour from a diff line before escaping it", () => {
    expect(renderDiffLines("-\u001b[31mold\u001b[0m")).toBe(
      '<span class="diff-del">-old</span>',
    );
  });
});
